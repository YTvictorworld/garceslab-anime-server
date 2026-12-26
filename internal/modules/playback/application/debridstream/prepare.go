package debridstream

// Garceslab Anime: choosing a release ahead of a stream ("prepare the next episode", #76, the
// subtitle translation's airing queue) and starting the prepared choice later without searching
// again (application/preparenext keeps the choices).

import (
	"context"
	"encoding/json"
	"errors"
	"seanime/internal/database/db_bridge"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	releases "seanime/internal/modules/releases/contracts"
	"strings"
)

// PreparedRelease is a release chosen ahead for an episode: what a later start uses instead of
// the auto-select (opaque outside this package).
type PreparedRelease struct {
	t          playbackTorrent
	providerID string
}

// ReleasePick is the result of PickRelease.
type ReleasePick struct {
	Found      bool
	Cached     bool
	ProviderID string
	InfoHash   string
	FileID     string
	FilePath   string
	Release    *PreparedRelease
}

// PreparedReleases gives a start of the profile in ctx the release prepared for its episode (once).
type PreparedReleases interface {
	TakeRelease(ctx context.Context, mediaID, episode int) (*PreparedRelease, bool)
}

// SetPreparedReleases sets where an auto-select start looks for a prepared release (nil: none).
func (r *Repository) SetPreparedReleases(p PreparedReleases) {
	if p == nil {
		r.prepared.Store(nil)
		return
	}
	r.prepared.Store(&p)
}

// silentStatusKey marks a search made ahead: its auto-select status goes to no device.
type silentStatusKey struct{}

func withSilentStatus(ctx context.Context) context.Context {
	return context.WithValue(ctx, silentStatusKey{}, true)
}

func silentStatus(ctx context.Context) bool {
	v, _ := ctx.Value(silentStatusKey{}).(bool)
	return v
}

var errNoMedia = errors.New("the anime couldn't be read")

// prepareMedia reads the anime for a search ahead (the start's own lookup).
func (r *Repository) prepareMedia(ctx context.Context, mediaID int) (*anilist.CompleteAnime, error) {
	cached := false
	if r.completeAnimeCache != nil {
		_, cached = r.completeAnimeCache.Get(mediaID)
	}
	if !cached && (r.platformRef == nil || r.platformRef.Get() == nil) {
		return nil, errNoMedia
	}
	media, _, err := r.streamManager.getMediaInfo(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	if media == nil {
		return nil, errNoMedia
	}
	return media, nil
}

// PickRelease runs the auto-select of mediaID's episode for the profile in ctx, as a stream start
// would (the profile's rules, the subtitle-aware step, cached releases first), without adding it
// or asking for a link. Nothing is shown on any device.
func (r *Repository) PickRelease(ctx context.Context, mediaID, episode int) (ReleasePick, error) {
	provider, err := r.GetProvider()
	if err != nil {
		return ReleasePick{}, err
	}
	media, err := r.prepareMedia(ctx, mediaID)
	if err != nil {
		return ReleasePick{}, err
	}
	findBest := r.streamManager.findBest
	if findBest == nil {
		findBest = r.findBestTorrent
	}
	pt, err := findBest(withSilentStatus(ctx), provider, media, episode, nil)
	if err != nil {
		return ReleasePick{}, err
	}
	if pt == nil || pt.torrent == nil {
		return ReleasePick{}, nil
	}
	providerID := provider.GetSettings().ID
	cached := false
	if hash := pt.torrent.InfoHash; hash != "" {
		_, cached = provider.GetInstantAvailability([]string{hash})[hash]
	}
	return ReleasePick{
		Found: true, Cached: cached, ProviderID: providerID,
		InfoHash: pt.torrent.InfoHash, FileID: pt.fileId, FilePath: pt.filepath,
		Release: &PreparedRelease{t: *pt, providerID: providerID},
	}, nil
}

// AddRelease adds a prepared release to the debrid service, so it is ready (or downloading)
// when the episode starts. The start adds it again, which the services answer with the same item.
func (r *Repository) AddRelease(_ context.Context, rel *PreparedRelease) error {
	if rel == nil || rel.t.torrent == nil {
		return errors.New("no release")
	}
	provider, err := r.GetProvider()
	if err != nil {
		return err
	}
	_, err = provider.AddTorrent(debrid.AddTorrentOptions{
		MagnetLink:   rel.t.torrent.MagnetLink,
		InfoHash:     rel.t.torrent.InfoHash,
		SelectFileId: rel.t.fileId,
	})
	return err
}

// NextEpisodeInfo returns the anime's episode count (-1: unknown) and the next episode to air
// (0: none known), for "has the next episode aired?".
func (r *Repository) NextEpisodeInfo(ctx context.Context, mediaID int) (total, nextAiring int, err error) {
	media, err := r.prepareMedia(ctx, mediaID)
	if err != nil {
		return 0, 0, err
	}
	total = -1
	if n := media.GetEpisodes(); n != nil {
		total = *n
	}
	if next := media.GetNextAiringEpisode(); next != nil {
		nextAiring = next.Episode
	}
	return total, nextAiring, nil
}

// SelectionKey sums up what decides the auto-select's choice for the profile in ctx: its
// auto-select profile, its TV player languages and the stream resolution. A release prepared
// with another key isn't used.
func (r *Repository) SelectionKey(ctx context.Context) string {
	key := struct {
		Profile    any    `json:"p"`
		Found      bool   `json:"f"`
		Subtitles  string `json:"s"`
		Audio      string `json:"a"`
		Ignored    string `json:"i"`
		Resolution string `json:"r"`
	}{}
	if r.db != nil {
		profile, found := db_bridge.FindAutoSelectProfileCtx(ctx, r.db)
		key.Profile, key.Found = profile, found
	}
	if hook := r.trackPreferenceFunc.Load(); hook != nil {
		key.Subtitles, key.Audio, key.Ignored, _ = (*hook)(ctx)
	}
	if st := r.sett(); st != nil {
		key.Resolution = st.StreamPreferredResolution
	}
	data, _ := json.Marshal(key)
	return string(data)
}

// takePrepared returns the release prepared for this start's profile and episode, if any and if
// it was chosen on the same debrid service.
func (r *Repository) takePrepared(ctx context.Context, provider debrid.Provider, mediaID, episode int) (*playbackTorrent, bool) {
	p := r.prepared.Load()
	if p == nil {
		return nil, false
	}
	rel, ok := (*p).TakeRelease(ctx, mediaID, episode)
	if !ok || rel == nil || rel.t.torrent == nil {
		return nil, false
	}
	if !strings.EqualFold(rel.providerID, provider.GetSettings().ID) {
		return nil, false
	}
	pt := rel.t
	return &pt, true
}

// findOrTakePrepared is the auto-select step of a start: the release prepared ahead for the
// profile's episode when there is one, else the search (findBest).
func (s *StreamManager) findOrTakePrepared(ctx context.Context, findBest func(ctx context.Context, provider debrid.Provider, media *anilist.CompleteAnime, episodeNumber int, onProgress func(string)) (*playbackTorrent, error),
	provider debrid.Provider, mediaID int, media *anilist.CompleteAnime, episodeNumber int, onProgress func(string)) (*playbackTorrent, error) {
	if pt, ok := s.repository.takePrepared(ctx, provider, mediaID, episodeNumber); ok {
		s.repository.logger.Info().Int("mediaId", mediaID).Int("episode", episodeNumber).
			Msgf("debridstream: Using the release prepared ahead: %s", pt.torrent.Name)
		return pt, nil
	}
	return findBest(ctx, provider, media, episodeNumber, onProgress)
}

// TrackProbeCache is the subtitle-aware auto-select's track list cache (nil without the releases
// module).
func (r *Repository) TrackProbeCache() releases.TrackProbeCache { return r.trackProbeCache }
