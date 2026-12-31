package core

// Garceslab Anime: local profiles wiring (see internal/modules/profiles/HOOKS.md).

import (
	"context"
	"errors"
	"os"
	"seanime/internal/catalog/anilist_platform"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/catalog/anilistcache"
	"seanime/internal/database/db"
	"seanime/internal/database/db_bridge"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/anime"
	"seanime/internal/modules/catalog/contracts/platform"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/modules/extensions/contracts/hook"
	continuity "seanime/internal/modules/library/contracts/continuity"
	lists "seanime/internal/modules/library/contracts/lists"
	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"
	"seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/player"
	"seanime/internal/profiles/metadata"
	"seanime/internal/releases/localfile"
	"seanime/internal/shared/sqlitex"
	"seanime/internal/user"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"strconv"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// openProfiles builds the profiles module through internal/host's hook (it opens profiles.db).
// Startup fails if it can't be opened, if foreign keys aren't enforced or if a migration fails:
// running without the profile store would silently mix user data. nil without the hook (mobile/:
// no profiles).
func openProfiles(open OpenProfilesFunc, cfg *Config, database *db.Database, ws events.WSEventManagerInterface, logger *zerolog.Logger) *ProfilesParts {
	if open == nil {
		return nil
	}
	dataDir := cfg.Data.AppDataDir
	if os.Getenv("TEST_ENV") == "true" {
		dataDir = "" // in-memory, like seanime.db in tests
	}
	parts, err := open(dataDir, database, ws, logger)
	if err != nil {
		logger.Fatal().Err(err).Msg("app: Failed to initialize profiles database")
	}
	return parts
}

// ProfilesRuntime is everything the local profiles add at runtime: the router
// platform behind AnilistPlatformRef, the playback lane (phase 1: one global
// playback, owned by the profile that started it), websocket tagging, the
// per-profile settings and watch history.
type ProfilesRuntime struct {
	Service profiles.Service
	// Router is the per-profile lists (the library module's, refactor step S-17d): every
	// platform call goes to the list of the profile in the context.
	Router lists.Lists
	Meta   *metadata.Service
	Lane   profiles.PlaybackLane
	Tags   profiles.ConnectionTags
	// Viewers are the phase 2 viewer sessions: up to SEANIME_MAX_VIEWERS (3)
	// debrid streams played directly by their devices at the same time.
	Viewers  sessions.Registry
	Settings ProfileSettingsStore
	History  continuity.HistoryStore
	// DirectAnilist is the anonymous client without the cache layer (public list
	// imports: the cache layer stores every user's collection under one key).
	DirectAnilist anilist.AnilistClient

	// relayedMedia is the anime of the relayed playback (0 if unknown), for
	// the playback attribution. Set by InstallProfilesRuntime.
	relayedMedia func() int

	lanePlatformRef *util.Ref[platform.Platform]
	laneWS          events.WSEventManagerInterface
	profileWS       func(profileID int64) events.WSEventManagerInterface
	logger          *zerolog.Logger

	watchMu     sync.Mutex
	watchRecent map[string]time.Time
	// trackPreference reads the TV player languages of the profile in a context; the debrid
	// client gets it in InstallProfilesRuntime (profiles-hook).
	trackPreference playback.TrackPreferenceFunc

	// closeAnilistCache stops the background work of the anonymous AniList cache layer (#118).
	closeAnilistCache func()

	// background is the work the runtime starts on its own (the mark watching when a device's
	// player opens an episode), which Shutdown waits for (#315).
	background backgroundWork
}

// Close stops the runtime's background work: it cancels the mark watching still running, refuses
// new work, and stops the AniList cache layer's background work. It never waits (Shutdown does)
// and can be called again.
func (rt *ProfilesRuntime) Close() {
	rt.background.stop()
	if rt.closeAnilistCache != nil {
		rt.closeAnilistCache()
	}
}

// Shutdown calls Close, then waits, until ctx ends, for the background work still running, so
// none of it writes to the profiles database after the server closes it (#315). If ctx ends
// first, it logs what is still running and returns ctx's error.
func (rt *ProfilesRuntime) Shutdown(ctx context.Context) error {
	rt.Close()
	still, err := rt.background.wait(ctx)
	if err != nil && rt.logger != nil {
		rt.logger.Warn().Strs("stillRunning", still).Msg("profiles: gave up waiting for the background work to stop")
	}
	return err
}

// profilesPlatformEnabled: the router replaces the AniList platform. Offline mode, the only case
// that turned it off, is parked (NewApp ignores "offline = true").
func profilesPlatformEnabled(cfg *Config) bool {
	return !cfg.Server.Offline
}

// newProfilesRuntime builds the shared anonymous metadata service and the router on the profiles
// module's parts; hooks is the server's hook manager.
func newProfilesRuntime(hooks hook.Manager, parts *ProfilesParts, database *db.Database,
	extensionBankRef *util.Ref[extension.UnifiedBank], anilistTransport *anilistapi.Transport, anilistHealth *anilistcache.Health,
	anilistCacheDir string, logger *zerolog.Logger, newHistory func(db *sqlitex.DB) continuity.HistoryStore, newLists NewProfileListsFunc) *ProfilesRuntime {

	direct := anilistapi.NewAnilistClient(anilistTransport, "", anilistCacheDir)
	anonRef := util.NewRef[anilist.AnilistClient](direct)
	helper := anilist_platform.NewPlatformHelper(hooks, extensionBankRef, database, logger)
	cacheLayer := anilistcache.NewCacheLayer(anilistHealth, anonRef)
	rt, err := NewProfilesRuntime(parts, cacheLayer, direct, helper, logger, newLists, anilistTransport, hooks)
	if err != nil {
		logger.Fatal().Err(err).Msg("app: Failed to initialize the profiles metadata service")
	}
	rt.closeAnilistCache = func() { anilistcache.CloseCacheLayer(cacheLayer) }
	// The per-profile watch history is the library module's store (refactor step S-17c).
	if newHistory != nil {
		rt.History = newHistory(parts.DB)
	}
	return rt
}

// NewProfilesRuntime builds the runtime on the profiles module's parts and the given anonymous
// AniList clients (cached for metadata, direct for public list imports). Tests pass a fake.
// newLists builds the per-profile lists (library.NewProfileLists); transport sends a token
// import's requests; hooks is the server's hook manager (the lists trigger the platform hooks).
func NewProfilesRuntime(parts *ProfilesParts, client anilist.AnilistClient,
	direct anilist.AnilistClient, helper *anilist_platform.PlatformHelper, logger *zerolog.Logger,
	newLists NewProfileListsFunc, transport *anilistapi.Transport, hooks hook.Manager) (*ProfilesRuntime, error) {
	meta, err := metadata.New(metadata.Options{
		Client:    client,
		Snapshots: parts.Snapshots,
		Helper:    helper,
		Logger:    logger,
	})
	if err != nil {
		return nil, err
	}
	if direct.IsAuthenticated() {
		return nil, metadata.ErrAuthenticatedClient
	}
	rt := &ProfilesRuntime{
		Service:       parts.Service,
		Meta:          meta,
		Router:        newLists(parts.DB, parts.Service, meta, direct, transport, logger, hooks),
		Lane:          parts.Lane,
		Tags:          parts.Tags,
		Viewers:       parts.Viewers,
		Settings:      parts.Settings,
		DirectAnilist: direct,
		laneWS:        parts.LaneWS,
		profileWS:     parts.ProfileWS,
		logger:        logger,
		watchRecent:   map[string]time.Time{},
	}
	rt.lanePlatformRef = util.NewRef[platform.Platform](rt.Router.LanePlatform(rt.Lane.Context))

	// Plugins act on behalf of the profile that owns the playback they react to (NewApp gives
	// the plugin API rt.PluginProfileContext and rt.PlaybackProfileContext).
	// Phase 2: a debrid stream start uses the auto-select profile of the profile that asked.
	db_bridge.ProfileAutoSelectCtxHook = func(ctx context.Context) (*anime.AutoSelectProfile, bool) {
		pid := profiles.IDFromContext(ctx)
		if pid <= 0 {
			return nil, false
		}
		p, found, err := rt.Settings.AutoSelect(ctx, pid)
		if err != nil || !found {
			return nil, true
		}
		return p, true
	}
	// Subtitle-aware debrid auto-select: the player languages of the profile that asked.
	rt.trackPreference = func(ctx context.Context) (string, string, string, bool) {
		pid := profiles.IDFromContext(ctx)
		if pid <= 0 {
			return "", "", "", false
		}
		prefs, err := rt.Settings.PlayerPrefs(ctx, pid)
		if err != nil {
			return "", "", "", false
		}
		return trackPreferenceOf(prefs)
	}
	// Torrent auto-selection during a stream start uses the lane owner's profile.
	db_bridge.ProfileAutoSelectHook = func() (*anime.AutoSelectProfile, bool) {
		ctx := rt.Lane.Context(context.Background())
		pid := profiles.IDFromContext(ctx)
		if pid <= 0 {
			return nil, false
		}
		p, found, err := rt.Settings.AutoSelect(ctx, pid)
		if err != nil || !found {
			return nil, false
		}
		return p, true
	}
	return rt, nil
}

// InstallProfilesRuntime connects the runtime to the app once the modules exist.
func (a *App) InstallProfilesRuntime() {
	rt := a.ProfilesRuntime
	if rt == nil {
		return
	}
	rt.Lane.SetActiveFunc(func() bool {
		if a.MediacoreCoordinator != nil {
			if _, ok := a.MediacoreCoordinator.GetActiveSession(); ok {
				return true
			}
		}
		return false
	})
	rt.relayedMedia = func() int {
		if a.MediacoreCoordinator == nil {
			return 0
		}
		if st, ok := a.MediacoreCoordinator.GetActivePlaybackState(); ok && st.PlaybackInfo != nil && st.PlaybackInfo.Media != nil {
			return st.PlaybackInfo.Media.GetID()
		}
		return 0
	}
	if a.playbackParts != nil && a.playbackParts.InstallViewerSessions != nil {
		a.playbackParts.InstallViewerSessions()
	}
	if a.DebridClientRepository != nil {
		a.DebridClientRepository.SetTrackPreference(rt.trackPreference)
		// #101: a start (and a release chosen ahead) uses the preferred resolution of the
		// profile in its context.
		a.DebridClientRepository.SetStreamResolution(func(ctx context.Context) (string, bool) {
			st := a.profileSettingsOf(ctx)
			if st == nil || st.Debrid == nil || st.Debrid.StreamPreferredResolution == nil {
				return "", false
			}
			return *st.Debrid.StreamPreferredResolution, true
		})
	}
	if a.TorrentstreamRepository != nil {
		a.TorrentstreamRepository.SetStreamResolution(func(ctx context.Context) (string, bool) {
			// The relayed torrent stream belongs to the lane owner when ctx has no profile.
			st := a.profileSettingsOf(rt.Lane.Context(ctx))
			if st == nil || st.Torrentstream == nil || st.Torrentstream.PreferredResolution == nil {
				return "", false
			}
			return *st.Torrentstream.PreferredResolution, true
		})
	}
	rt.Lane.SetOnAcquire(func(p *profiles.Profile) {
		// The playback modules get the collection of the profile that plays.
		ctx := profiles.WithProfile(context.Background(), p)
		col, err := rt.Router.GetAnimeCollection(ctx, false)
		if err != nil {
			return
		}
		if a.DirectStreamManager != nil {
			a.DirectStreamManager.SetAnimeCollection(col)
		}
	})
	if a.ContinuityManager != nil {
		a.ContinuityManager.SetHistoryStore(rt.History,
			func() context.Context { return rt.Lane.Context(context.Background()) },
			func(ctx context.Context) *continuity.Settings {
				pid := profiles.IDFromContext(ctx)
				if pid <= 0 {
					return nil
				}
				st, err := rt.Settings.Get(ctx, pid)
				if err != nil || st.Library == nil || st.Library.EnableWatchContinuity == nil {
					return nil
				}
				return &continuity.Settings{WatchContinuityEnabled: *st.Library.EnableWatchContinuity}
			})
	}
	if a.MediacoreCoordinator != nil {
		a.MediacoreCoordinator.RegisterEventCallback(func(ev player.Event) bool {
			if e, ok := ev.(*player.PlaybackLoadedEvent); ok {
				state := e.State
				// In the background (the media core doesn't wait for it), owned by the runtime
				// like a direct session's mark watching: shutdown waits for it (#315).
				rt.background.start("mark watching (relayed)", context.Background(), func(ctx context.Context) {
					a.onProfilePlaybackLoaded(ctx, state)
				})
			}
			return true
		})
	}
}

// playbackPlatformRef is the platform given to the server-side playback modules.
func (a *App) playbackPlatformRef() *util.Ref[platform.Platform] {
	if a.ProfilesRuntime != nil {
		return a.ProfilesRuntime.lanePlatformRef
	}
	return a.AnilistPlatformRef
}

// playbackWS is the event manager given to the server-side playback modules: their
// "broadcasts" only reach the devices of the profile that owns the playback.
func (a *App) playbackWS() events.WSEventManagerInterface {
	if a.ProfilesRuntime != nil {
		return a.ProfilesRuntime.laneWS
	}
	return a.WSEventManager
}

// ProfileWS returns an event manager whose broadcasts only reach one profile.
func (a *App) ProfileWS(profileID int64) events.WSEventManagerInterface {
	if a.ProfilesRuntime == nil || profileID <= 0 {
		return a.WSEventManager
	}
	return a.ProfilesRuntime.profileWS(profileID)
}

//----------------------------------------------------------------------------------------------------------------------
// Context-aware collection accessors (plan §3.4.2). Handlers pass
// c.Request().Context(), which carries the request's profile.

func (a *App) GetAnimeCollectionCtx(ctx context.Context, bypassCache bool) (*anilist.AnimeCollection, error) {
	return a.AnilistPlatformRef.Get().GetAnimeCollection(ctx, bypassCache)
}

func (a *App) GetRawAnimeCollectionCtx(ctx context.Context, bypassCache bool) (*anilist.AnimeCollection, error) {
	return a.AnilistPlatformRef.Get().GetRawAnimeCollection(ctx, bypassCache)
}

func (a *App) GetMangaCollectionCtx(ctx context.Context, bypassCache bool) (*anilist.MangaCollection, error) {
	return a.AnilistPlatformRef.Get().GetMangaCollection(ctx, bypassCache)
}

func (a *App) GetRawMangaCollectionCtx(ctx context.Context, bypassCache bool) (*anilist.MangaCollection, error) {
	return a.AnilistPlatformRef.Get().GetRawMangaCollection(ctx, bypassCache)
}

// GlobalAnimeCollection is the collection for server-wide features (scanner, auto
// downloader rules, Nakama host): the union of every profile's list.
func (a *App) GlobalAnimeCollection(ctx context.Context) (*anilist.AnimeCollection, error) {
	if a.ProfilesRuntime == nil {
		return a.GetAnimeCollectionCtx(ctx, false)
	}
	return a.ProfilesRuntime.Router.UnionAnimeCollection(context.WithoutCancel(ctx))
}

// RefreshAnimeCollectionCtx refreshes the collection of the profile in ctx. Without
// profiles it is RefreshAnimeCollection.
func (a *App) RefreshAnimeCollectionCtx(ctx context.Context) (*anilist.AnimeCollection, error) {
	if a.ProfilesRuntime == nil {
		return a.RefreshAnimeCollection()
	}
	return a.refreshAnimeCollectionProfiles(ctx)
}

func (a *App) refreshAnimeCollectionProfiles(ctx context.Context) (*anilist.AnimeCollection, error) {
	rt := a.ProfilesRuntime
	go func() {
		a.OnRefreshAnilistCollectionFuncs.Range(func(key string, f func()) bool {
			go f()
			return true
		})
	}()

	ret, err := rt.Router.RefreshAnimeCollection(ctx)
	if err != nil {
		return nil, err
	}
	pid := profiles.IDFromContext(ctx)

	// Playback modules: the collection of the profile that owns the playback lane.
	if pid == rt.Lane.OwnerID() {
		if a.DirectStreamManager != nil {
			a.DirectStreamManager.SetAnimeCollection(ret)
		}
	}
	// The union of every profile's list fed the auto scanner (plan §3.4.3), parked with the local
	// library scanner (S-16b).

	if pid > 0 {
		a.ProfileWS(pid).SendEvent(events.RefreshedAnilistAnimeCollection, nil)
	} else {
		a.WSEventManager.SendEvent(events.RefreshedAnilistAnimeCollection, nil)
	}
	return ret, nil
}

//----------------------------------------------------------------------------------------------------------------------
// Users, settings

// ProfileUser builds status.user from a profile (plan §3.4.3). IsSimulated stays
// true so the clients treat the app as "without AniList".
func ProfileUser(p *profiles.Profile) *user.User {
	u := user.NewSimulatedUser()
	if p == nil || u.Viewer == nil {
		return u
	}
	u.Viewer.Name = p.Name
	if p.AvatarURL != "" {
		u.Viewer.Avatar = &anilist.GetViewer_Viewer_Avatar{Large: new(p.AvatarURL), Medium: new(p.AvatarURL)}
	}
	return u
}

// EffectiveSettings returns the global settings with the overrides of the profile in ctx.
func (a *App) EffectiveSettings(ctx context.Context, global *models.Settings) *models.Settings {
	if a.ProfilesRuntime == nil || global == nil {
		return global
	}
	pid := profiles.IDFromContext(ctx)
	if pid <= 0 {
		return global
	}
	st, err := a.ProfilesRuntime.Settings.Get(ctx, pid)
	if err != nil {
		return global
	}
	return a.ProfilesRuntime.Settings.Effective(global, st)
}

// profileSettingsOf returns the settings of the profile in ctx (nil: no profiles runtime, no
// profile, or they can't be read; the global values apply).
func (a *App) profileSettingsOf(ctx context.Context) *settings.ProfileSettings {
	if a.ProfilesRuntime == nil {
		return nil
	}
	pid := profiles.IDFromContext(ctx)
	if pid <= 0 {
		return nil
	}
	st, err := a.ProfilesRuntime.Settings.Get(ctx, pid)
	if err != nil {
		return nil
	}
	return st
}

// EffectiveDebrid returns the debrid settings with the streaming preferences of the profile in
// ctx (#101: auto-select, preferred resolution, include in the library). Without a profile, the
// global values.
func (a *App) EffectiveDebrid(ctx context.Context, global *models.DebridSettings) *models.DebridSettings {
	st := a.profileSettingsOf(ctx)
	if st == nil || global == nil {
		return global
	}
	return a.ProfilesRuntime.Settings.EffectiveDebrid(global, st)
}

// EffectiveTorrentstream returns the torrent streaming settings with the preferences of the
// profile in ctx (#101). Without a profile, the global values.
func (a *App) EffectiveTorrentstream(ctx context.Context, global *models.TorrentstreamSettings) *models.TorrentstreamSettings {
	st := a.profileSettingsOf(ctx)
	if st == nil || global == nil {
		return global
	}
	return a.ProfilesRuntime.Settings.EffectiveTorrentstream(global, st)
}

// SaveProfileDebridFromBody takes the streaming preferences of the profile in ctx out of a debrid
// settings body (next) before it is saved globally: they go to the profile and next keeps prev's
// values. Without a profile they may not change (profiles.ErrProfileRequired). Without the
// profiles runtime it does nothing.
func (a *App) SaveProfileDebridFromBody(ctx context.Context, prev, next *models.DebridSettings) error {
	if a.ProfilesRuntime == nil {
		return nil
	}
	return a.ProfilesRuntime.Settings.ApplyDebridBody(ctx, profiles.IDFromContext(ctx), prev, next)
}

// SaveProfileTorrentstreamFromBody is SaveProfileDebridFromBody for the torrent streaming
// settings.
func (a *App) SaveProfileTorrentstreamFromBody(ctx context.Context, prev, next *models.TorrentstreamSettings) error {
	if a.ProfilesRuntime == nil {
		return nil
	}
	return a.ProfilesRuntime.Settings.ApplyTorrentstreamBody(ctx, profiles.IDFromContext(ctx), prev, next)
}

//----------------------------------------------------------------------------------------------------------------------
// Native auto-watching (plan §3.8)

const markWatchingDedupe = 30 * time.Minute

func (a *App) onProfilePlaybackLoaded(ctx context.Context, state player.PlaybackState) {
	defer util.HandlePanicInModuleThen("core/onProfilePlaybackLoaded", func() {})
	rt := a.ProfilesRuntime
	info := state.PlaybackInfo
	if rt == nil || info == nil || info.Media == nil || info.Episode == nil || info.IsNakamaWatchParty {
		return
	}
	episode := info.Episode.GetProgressNumber()
	if info.Episode.Type != "" && info.Episode.Type != localfile.LocalFileTypeMain {
		episode = 0
	}
	a.markProfileWatchingOnStart(rt.Lane.Context(ctx), info.Media.GetID(), episode)
}

// markProfileWatchingOnStart is the native auto-watching for the profile in ctx:
// the anime goes to "Watching" when an episode starts (phase 1: from the media
// core of the relayed lane; phase 2: also when a direct session's player starts).
func (a *App) markProfileWatchingOnStart(ctx context.Context, mediaID int, episode int) {
	defer util.HandlePanicInModuleThen("core/markProfileWatchingOnStart", func() {})
	rt := a.ProfilesRuntime
	if rt == nil || mediaID <= 0 {
		return
	}
	pid := profiles.IDFromContext(ctx)
	if pid <= 0 {
		return
	}
	st, err := rt.Settings.Get(ctx, pid)
	if err != nil {
		return
	}
	enabled, completedAction := st.MarkWatching()
	if !enabled {
		return
	}

	key := strconv.FormatInt(pid, 10) + "|" + strconv.Itoa(mediaID) + "|" + strconv.Itoa(episode)
	rt.watchMu.Lock()
	if last, ok := rt.watchRecent[key]; ok && time.Since(last) < markWatchingDedupe {
		rt.watchMu.Unlock()
		return
	}
	rt.watchRecent[key] = time.Now()
	for k, t := range rt.watchRecent {
		if time.Since(t) > markWatchingDedupe {
			delete(rt.watchRecent, k)
		}
	}
	rt.watchMu.Unlock()

	action, err := rt.Router.For(pid).MarkWatchingOnStart(ctx, mediaID, episode, lists.MarkWatchingOptions{
		CompletedAction: anilist.MediaListStatus(completedAction),
	})
	if err != nil {
		rt.watchMu.Lock()
		delete(rt.watchRecent, key) // retry on the next event
		rt.watchMu.Unlock()
		a.Logger.Warn().Err(err).Int("mediaId", mediaID).Int64("profileId", pid).Msg("profiles: Could not mark the anime as watching")
		return
	}
	a.Logger.Debug().Str("action", string(action)).Int("mediaId", mediaID).Int("episode", episode).Int64("profileId", pid).Msg("profiles: Mark watching on start")
	if action != lists.WatchingNone {
		_, _ = a.RefreshAnimeCollectionCtx(ctx)
	}
}

//----------------------------------------------------------------------------------------------------------------------
// Phase 2: viewer sessions (internal/modules/profiles/application/sessions, docs/features/phase2-direct-play.md)

// The viewer sessions' playback side (starting a debrid stream with its slot, connecting the
// registry to the lane and to the debrid streams) is the playback module's since refactor step
// S-15 (d): internal/modules/playback/application/viewersessions.

// ViewerSessions returns the viewer sessions registry (nil without profiles).
func (a *App) ViewerSessions() sessions.Registry {
	if a.ProfilesRuntime == nil {
		return nil
	}
	return a.ProfilesRuntime.Viewers
}

// playbackLane returns the relayed playback lane (nil without profiles).
func (a *App) playbackLane() profiles.PlaybackLane {
	if a.ProfilesRuntime == nil {
		return nil
	}
	return a.ProfilesRuntime.Lane
}

// OnDirectSessionPlaying runs when a direct session's player starts the episode
// (manual tracking start): the native auto-watching for the session's profile.
//
// The mark watching runs in the background (the player shouldn't wait for it), owned by the
// profiles runtime: shutdown cancels it and waits for it before closing the profiles database
// (#315), and once the runtime is closed it no longer starts.
func (a *App) OnDirectSessionPlaying(ctx context.Context, mediaID int, episode int) {
	rt := a.ProfilesRuntime
	if rt == nil {
		return
	}
	rt.background.start("mark watching", ctx, func(ctx context.Context) {
		a.markProfileWatchingOnStart(ctx, mediaID, episode)
	})
}

// ErrAnilistLoginDisabled: profiles never log in to AniList (plan §3.4.3). It is the profiles
// contract's error (refactor step S-19 (b)), so the login route answers with the same one.
var ErrAnilistLoginDisabled = profiles.ErrAnilistLoginDisabled

//----------------------------------------------------------------------------------------------------------------------
// Import of the server's AniList account (plan §3.5, one-time migration)

// serverAccountCollectionKey is the CacheLayer key of the account's collection
// (generateCacheKey("collection", nil)).
const serverAccountCollectionKey = "collection-nil"

// ServerAccountAnimeCollection returns the anime list of the server's existing
// AniList account without using its token: the collection cached by the AniList
// platform, else the account's public list (anonymous), else the local
// (simulated) account's collection.
func (a *App) ServerAccountAnimeCollection(ctx context.Context) (*anilist.AnimeCollection, string, error) {
	rt := a.ProfilesRuntime
	if rt == nil {
		return nil, "", errors.New("profiles are not available")
	}
	hasEntries := func(c *anilist.AnimeCollection) bool {
		for _, l := range c.GetMediaListCollection().GetLists() {
			if len(l.GetEntries()) > 0 {
				return true
			}
		}
		return false
	}
	username := ""
	if acc, err := a.Database.GetAccount(); err == nil && acc != nil {
		username = acc.Username
	}
	if username != "" {
		if fc, err := filecache.NewCacher(a.AnilistCacheDir); err == nil {
			var col anilist.AnimeCollection
			found, gerr := fc.GetPerm(filecache.NewPermanentBucket(anilistcache.AnimeCollectionBucket), serverAccountCollectionKey, &col)
			if gerr == nil && found && hasEntries(&col) {
				return &col, "server-account-cache:" + username, nil
			}
		}
		col, err := rt.Router.PublicAnimeCollection(ctx, username)
		if err == nil && hasEntries(col) {
			return col, "server-account-public:" + username, nil
		}
	}
	if a.ServerLocalAccountCollection != nil {
		if c, ok := a.ServerLocalAccountCollection(); ok && hasEntries(c) {
			return c, "server-local-account", nil
		}
	}
	return nil, "", lists.ErrNothingToImport
}

// trackPreferenceOf is a profile's language preference for the subtitle-aware auto-select: the
// subtitle and audio languages shared by the TV and the web (#393) and the TV's ignored subtitle
// labels; ok is false when the profile has no languages of its own.
func trackPreferenceOf(prefs *settings.PlayerPrefs) (subs, audio, ignored string, ok bool) {
	if prefs == nil {
		return "", "", "", false
	}
	prefs = prefs.Resolved()
	sh := prefs.Shared
	if sh == nil || (sh.PreferredSubtitleLanguages == nil && sh.PreferredAudioLanguages == nil) {
		return "", "", "", false
	}
	deref := func(v *string) string {
		if v == nil {
			return ""
		}
		return *v
	}
	if prefs.TV != nil {
		ignored = deref(prefs.TV.IgnoredSubtitleLabels)
	}
	return deref(sh.PreferredSubtitleLanguages), deref(sh.PreferredAudioLanguages), ignored, true
}
