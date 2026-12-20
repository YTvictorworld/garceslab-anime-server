package core

import (
	"context"
	"errors"
	"seanime/internal/catalog/anilist_platform"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/user"
	"seanime/internal/util"
	"time"

	"github.com/goccy/go-json"
)

// GetUser returns the currently logged-in user or a simulated one.
func (a *App) GetUser() *user.User {
	u := a.user.Load()
	if u == nil {
		return user.NewSimulatedUser()
	}
	return u
}

// ServerReady reports whether the server finished its first AniList refresh (or had nothing to
// refresh). Safe to call while that refresh runs.
func (a *App) ServerReady() bool { return a.serverReady.Load() }

// GetUsername returns the username of the currently logged-in user
func (a *App) GetUsername() string {
	u := a.user.Load()
	if u == nil || u.Viewer == nil {
		return ""
	}
	return u.Viewer.GetName()
}

func (a *App) GetUserAnilistToken() string {
	if a.ProfilesRuntime != nil { // profiles-hook: never send the server's token
		return ""
	}
	u := a.user.Load()
	if u == nil || u.Token == user.SimulatedUserToken {
		return ""
	}

	return u.Token
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// UpdatePlatform changes the current platform to the provided one.
func (a *App) UpdatePlatform(platform platform.Platform) {
	if a.ProfilesRuntime != nil { // profiles-hook: the profiles router stays installed
		a.Logger.Warn().Msg("app: Platform switch ignored, local profiles use AniList anonymously")
		platform.Close()
		return
	}
	if a.AnilistPlatformRef.IsPresent() {
		a.AnilistPlatformRef.Get().Close()
	}
	a.AnilistPlatformRef.Set(platform)
	a.AddOnRefreshAnilistCollectionFunc("anilist-platform", func() {
		a.AnilistPlatformRef.Get().ClearCache()
	})
}

// UpdateAnilistClientToken will update the Anilist Client Wrapper token.
// This function should be called when a user logs in
func (a *App) UpdateAnilistClientToken(token string) {
	ac := anilistapi.NewAnilistClient(a.AnilistTransport, token, a.AnilistCacheDir)
	a.AnilistClientRef.Set(ac)
}

func (a *App) UseOfficialAnilistClient() error {
	previousProvider := a.AnilistTransport.CurrentRequestProvider()
	a.AnilistTransport.UseOfficialAPI()

	if err := a.applyRuntimeAnilistClient(anilistapi.NewAnilistClient(a.AnilistTransport, a.Database.GetAnilistToken(), a.AnilistCacheDir)); err != nil {
		_ = a.AnilistTransport.SetRequestProvider(previousProvider)
		return err
	}

	return nil
}

func (a *App) UseCustomAnimeClient(config anilistapi.CustomClientConfig) error {
	previousProvider := a.AnilistTransport.CurrentRequestProvider()
	if err := a.AnilistTransport.UseCustomAPI(config); err != nil {
		return err
	}

	if err := a.applyRuntimeAnilistClient(anilistapi.NewAnilistClient(a.AnilistTransport, config.Token, a.AnilistCacheDir)); err != nil {
		_ = a.AnilistTransport.SetRequestProvider(previousProvider)
		return err
	}

	return nil
}

func (a *App) applyRuntimeAnilistClient(client anilist.AnilistClient) error {
	if a.ProfilesRuntime != nil { // profiles-hook
		return ErrAnilistLoginDisabled
	}
	if a.IsOffline() {
		return errors.New("anilist runtime switch is unavailable in offline mode")
	}

	nextUser := user.NewSimulatedUser()
	provider := a.AnilistTransport.CurrentRequestProviderName()

	if client.IsAuthenticated() {
		viewer, err := fetchRuntimeViewer(provider, func() (*anilist.GetViewer, error) {
			return client.GetViewer(context.Background())
		}, time.Sleep)
		if err != nil {
			return err
		}

		token := ""
		if provider == anilistapi.OfficialRequestProviderName {
			token = a.Database.GetAnilistToken()
		}

		nextUser = &user.User{
			Viewer: viewer.GetViewer(),
			Token:  token,
		}
	}

	a.AnilistClientRef.Set(client)

	// Offline mode and its "no account" simulated platform are parked (internal/parked/offline):
	// the AniList platform is used with or without a login (profiles never reach this code).
	var nextPlatform platform.Platform = anilist_platform.NewAnilistPlatformWithHooks(a.HookManager, a.AnilistHealth, a.AnilistClientRef, a.ExtensionBankRef, a.Logger, a.Database, a.LogoutFromAnilist)

	a.UpdatePlatform(nextPlatform)
	a.user.Store(nextUser)
	a.AnilistPlatformRef.Get().SetUsername(nextUser.Viewer.Name)
	a.InitOrRefreshModules()

	if _, err := a.RefreshAnimeCollection(); err != nil {
		return err
	}

	if _, err := a.RefreshMangaCollection(); err != nil {
		return err
	}

	return nil
}

var customClientViewerRetryDelays = []time.Duration{
	500 * time.Millisecond,
	time.Second,
	2 * time.Second,
	3 * time.Second,
}

func fetchRuntimeViewer(provider string, getViewer func() (*anilist.GetViewer, error), sleep func(time.Duration)) (*anilist.GetViewer, error) {
	viewer, err := getViewer()
	if err == nil || provider == anilistapi.OfficialRequestProviderName {
		return viewer, err
	}

	for _, delay := range customClientViewerRetryDelays {
		sleep(delay)
		viewer, err = getViewer()
		if err == nil {
			return viewer, nil
		}
	}

	return nil, err
}

func (a *App) LoginToAnilist(token string) error {
	if a.ProfilesRuntime != nil { // profiles-hook
		return ErrAnilistLoginDisabled
	}
	if token == "" {
		return errors.New("token is empty")
	}

	a.UpdateAnilistClientToken(token)

	getViewer, err := a.AnilistClientRef.Get().GetViewer(context.Background())
	if err != nil {
		a.Logger.Error().Msg("Could not authenticate to AniList")
		return err
	}

	if len(getViewer.Viewer.Name) == 0 {
		return errors.New("could not find user")
	}

	bytes, err := json.Marshal(getViewer.Viewer)
	if err != nil {
		a.Logger.Err(err).Msg("scan: could not save local files")
	}

	_, err = a.Database.UpsertAccount(&models.Account{
		BaseModel: models.BaseModel{
			ID:        1,
			UpdatedAt: time.Now(),
		},
		Username: getViewer.Viewer.Name,
		Token:    token,
		Viewer:   bytes,
	})
	if err != nil {
		return err
	}

	a.Logger.Info().Msg("app: Authenticated to AniList")

	anilistPlatform := anilist_platform.NewAnilistPlatformWithHooks(a.HookManager, a.AnilistHealth, a.AnilistClientRef, a.ExtensionBankRef, a.Logger, a.Database, a.LogoutFromAnilist)
	a.UpdatePlatform(anilistPlatform)

	a.InitOrRefreshAnilistData()
	a.InitOrRefreshModules()

	go func() {
		defer util.HandlePanicThen(func() {})
		a.InitOrRefreshTorrentstreamSettings()
		a.InitOrRefreshMediastreamSettings()
		a.InitOrRefreshDebridSettings()
	}()

	return nil
}

// LogoutFromAnilist clears the AniList token.
// This is called internally when the token is detected as invalid.
func (a *App) LogoutFromAnilist() {
	if a.ProfilesRuntime != nil { // profiles-hook: nothing to log out of; keep the account for the one-time import
		return
	}
	// prevent multiple concurrent calls (e.g. from parallel failing requests)
	if !a.logoutInProgress.CompareAndSwap(false, true) {
		return
	}
	defer a.logoutInProgress.Store(false)

	a.UpdateAnilistClientToken("")

	// The simulated platform is parked with offline mode: keep the AniList platform, logged out.
	a.UpdatePlatform(anilist_platform.NewAnilistPlatformWithHooks(a.HookManager, a.AnilistHealth, a.AnilistClientRef, a.ExtensionBankRef, a.Logger, a.Database, a.LogoutFromAnilist))

	_, _ = a.Database.UpsertAccount(&models.Account{
		BaseModel: models.BaseModel{
			ID:        1,
			UpdatedAt: time.Now(),
		},
		Username: "",
		Token:    "",
		Viewer:   nil,
	})

	a.Logger.Debug().Msg("app: Logged out from AniList")

	a.InitOrRefreshModules()
	a.InitOrRefreshAnilistData()
}

// GetAnimeCollection returns the user's Anilist collection if it in the cache, otherwise it queries Anilist for the user's collection.
// When bypassCache is true, it will always query Anilist for the user's collection
func (a *App) GetAnimeCollection(bypassCache bool) (*anilist.AnimeCollection, error) {
	return a.AnilistPlatformRef.Get().GetAnimeCollection(context.Background(), bypassCache)
}

// GetRawAnimeCollection is the same as GetAnimeCollection but returns the raw collection that includes custom lists
func (a *App) GetRawAnimeCollection(bypassCache bool) (*anilist.AnimeCollection, error) {
	return a.AnilistPlatformRef.Get().GetRawAnimeCollection(context.Background(), bypassCache)
}

// RefreshAnimeCollection queries Anilist for the user's collection
func (a *App) RefreshAnimeCollection() (*anilist.AnimeCollection, error) {
	if a.ProfilesRuntime != nil { // profiles-hook: the playback lane owner's collection
		return a.refreshAnimeCollectionProfiles(a.ProfilesRuntime.Lane.Context(context.Background()))
	}
	go func() {
		a.OnRefreshAnilistCollectionFuncs.Range(func(key string, f func()) bool {
			go f()
			return true
		})
	}()

	ret, err := a.AnilistPlatformRef.Get().RefreshAnimeCollection(context.Background())

	if err != nil {
		return nil, err
	}

	// Save the collection to DirectStreamManager
	a.DirectStreamManager.SetAnimeCollection(ret)

	a.WSEventManager.SendEvent(events.RefreshedAnilistAnimeCollection, nil)

	return ret, nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// GetMangaCollection is the same as GetAnimeCollection but for manga
func (a *App) GetMangaCollection(bypassCache bool) (*anilist.MangaCollection, error) {
	return a.AnilistPlatformRef.Get().GetMangaCollection(context.Background(), bypassCache)
}

// GetRawMangaCollection does not exclude custom lists
func (a *App) GetRawMangaCollection(bypassCache bool) (*anilist.MangaCollection, error) {
	return a.AnilistPlatformRef.Get().GetRawMangaCollection(context.Background(), bypassCache)
}

// RefreshMangaCollection queries Anilist for the user's manga collection
func (a *App) RefreshMangaCollection() (*anilist.MangaCollection, error) {
	mc, err := a.AnilistPlatformRef.Get().RefreshMangaCollection(context.Background())

	if err != nil {
		return nil, err
	}

	a.WSEventManager.SendEvent(events.RefreshedAnilistMangaCollection, nil)

	return mc, nil
}
