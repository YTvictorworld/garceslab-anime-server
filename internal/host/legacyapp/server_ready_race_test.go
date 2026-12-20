package legacyapp_test

import (
	"context"
	"errors"
	"seanime/internal/core"
	"seanime/internal/events"
	"seanime/internal/host/legacyapp"
	"seanime/internal/host/seanimedb"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The AniList refresh started by InitOrRefreshAnilistData sets "server ready" from its own
// goroutine, and an AniList login or logout replaces the account, while /status and the other
// requests read both. They were plain fields of core.App: run with -race, these tests failed on
// the old code with "DATA RACE" (#348). The reads below are never ordered with the writes (the
// test only waits for the refresh afterwards), so the race detector sees the conflict on every
// run, whichever goroutine gets there first.

// refreshPlatform is an AniList platform whose collection refreshes fail at once (no network);
// closing mangaRefreshed tells the test that the refresh goroutine is done.
type refreshPlatform struct {
	platform.Platform
	mangaRefreshed chan struct{}
}

func (p *refreshPlatform) SetUsername(string) {}

func (p *refreshPlatform) RefreshAnimeCollection(context.Context) (*anilist.AnimeCollection, error) {
	return nil, errors.New("offline")
}

func (p *refreshPlatform) RefreshMangaCollection(context.Context) (*anilist.MangaCollection, error) {
	close(p.mangaRefreshed)
	return nil, errors.New("offline")
}

// newRefreshApp returns an app without an AniList account (a simulated user), as a fresh server.
func newRefreshApp(t *testing.T) (*core.App, *refreshPlatform) {
	t.Helper()
	logger := util.NewLogger()
	database, err := seanimedb.OpenForTests(t.TempDir(), "server_ready_race", logger)
	require.NoError(t, err)
	p := &refreshPlatform{mangaRefreshed: make(chan struct{})}
	return &core.App{
		Logger:                          logger,
		Database:                        database,
		WSEventManager:                  events.NewWSEventManager(logger),
		AnilistPlatformRef:              util.NewRef[platform.Platform](p),
		OnRefreshAnilistCollectionFuncs: result.NewMap[string, func()](),
	}, p
}

func waitClosed(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// /status reads "server ready" while the AniList refresh's goroutine sets it.
func TestServerReadyIsSafeWhileTheAnilistRefreshRuns(t *testing.T) {
	app, p := newRefreshApp(t)
	status := legacyapp.New(app)

	app.InitOrRefreshAnilistData() // starts the refresh goroutine, which sets "server ready"
	require.True(t, status.ServerReady(), "no AniList account: ready at once")
	waitClosed(t, p.mangaRefreshed, "the AniList refresh")
	require.True(t, status.ServerReady())
}

// Requests read the AniList account while a login, logout or refresh replaces it.
func TestTheAnilistAccountIsSafeWhileItIsReplaced(t *testing.T) {
	app, p := newRefreshApp(t)
	routes := legacyapp.New(app)

	refreshed := make(chan struct{})
	go func() { // what a logout does: InitOrRefreshAnilistData from another goroutine
		defer close(refreshed)
		app.InitOrRefreshAnilistData()
	}()
	require.NotNil(t, routes.GetUser())
	require.Empty(t, routes.GetUserAnilistToken())
	_ = routes.GetUsername()
	waitClosed(t, refreshed, "the account refresh")
	waitClosed(t, p.mangaRefreshed, "the AniList refresh")
	require.True(t, routes.GetUser().IsSimulated, "no AniList account: a simulated user")
}
