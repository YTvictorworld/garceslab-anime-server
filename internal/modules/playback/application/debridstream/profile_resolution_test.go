package debridstream

import (
	"context"
	"errors"
	"sync"
	"testing"

	"seanime/internal/database/db_bridge"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/anime"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	profiles "seanime/internal/modules/profiles/contracts"
	releases "seanime/internal/modules/releases/contracts"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resolutionAutoSelect records the resolutions each search was asked for.
type resolutionAutoSelect struct {
	releases.AutoSelect
	mu   sync.Mutex
	asks map[int64][]string
}

func (a *resolutionAutoSelect) FindBestTorrent(ctx context.Context, _ *anilist.CompleteAnime, _ int, profile *anime.AutoSelectProfile,
	_ releases.SelectionMode, _ func([]*hibiketorrent.AnimeTorrent) []*releases.TorrentWithCacheStatus, _ releases.TorrentClient,
	_ debrid.Provider, _ ...releases.FindOption) (*releases.Result, error) {
	a.mu.Lock()
	a.asks[profiles.IDFromContext(ctx)] = profile.Resolutions
	a.mu.Unlock()
	return nil, errors.New("no torrents found")
}

// profileResolutions is the profiles-hook of a server with two profiles: 5 prefers 720p, 6 has
// no resolution of its own.
func profileResolutions(ctx context.Context) (string, bool) {
	if profiles.IDFromContext(ctx) == 5 {
		return "720", true
	}
	return "", false
}

// #101: a start (and a release chosen ahead, in the background) looks for the preferred
// resolution of the profile it is for; a profile without one, the server's.
func TestAutoSelectUsesTheProfilesResolution(t *testing.T) {
	// No auto-select profile of their own, without a database: the resolution decides.
	prev := db_bridge.ProfileAutoSelectHook
	db_bridge.ProfileAutoSelectHook = func() (*anime.AutoSelectProfile, bool) { return &anime.AutoSelectProfile{}, true }
	t.Cleanup(func() { db_bridge.ProfileAutoSelectHook = prev })

	provider := newScriptedProvider()
	repo, _, _ := newSessionTestRepo(t, provider)
	repo.settings.StreamPreferredResolution = "1080"
	fake := &resolutionAutoSelect{asks: map[int64][]string{}}
	repo.autoSelect = fake
	repo.SetStreamResolution(profileResolutions)

	media := &anilist.CompleteAnime{ID: 1}
	_, err := repo.findBestTorrent(profileCtx(5), provider, media, 3, nil)
	require.Error(t, err)
	_, err = repo.findBestTorrent(profileCtx(6), provider, media, 3, nil)
	require.Error(t, err)
	assert.Equal(t, []string{"720"}, fake.asks[5])
	assert.Equal(t, []string{"1080"}, fake.asks[6])

	// The background "prepare the next episode" search carries the profile in its context.
	delete(fake.asks, 5)
	_, err = repo.PickRelease(profileCtx(5), 1, 4)
	require.Error(t, err)
	assert.Equal(t, []string{"720"}, fake.asks[5], "the release chosen ahead uses the profile's resolution too")

	// Without the hook (no profiles): the server's value, as before.
	repo.SetStreamResolution(nil)
	_, _ = repo.findBestTorrent(profileCtx(5), provider, media, 3, nil)
	assert.Equal(t, []string{"1080"}, fake.asks[5])
}

// A release prepared ahead is only used with the same resolution: the key holds the profile's.
func TestSelectionKeyHoldsTheProfilesResolution(t *testing.T) {
	provider := newScriptedProvider()
	repo, _, _ := newSessionTestRepo(t, provider)
	repo.settings.StreamPreferredResolution = "1080"
	repo.SetStreamResolution(profileResolutions)

	k5, k6 := repo.SelectionKey(profileCtx(5)), repo.SelectionKey(profileCtx(6))
	assert.Contains(t, k5, `"r":"720"`)
	assert.Contains(t, k6, `"r":"1080"`)
	assert.NotEqual(t, k5, k6)

	// The profile changes its resolution: the key changes, so the prepared release isn't used.
	repo.SetStreamResolution(func(ctx context.Context) (string, bool) { return "480", true })
	assert.NotEqual(t, k5, repo.SelectionKey(profileCtx(5)))
}

// The hook is set while starts read it (go test -race).
func TestStreamResolutionHookRace(t *testing.T) {
	provider := newScriptedProvider()
	repo, _, _ := newSessionTestRepo(t, provider)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(2)
		go func() { defer wg.Done(); repo.SetStreamResolution(profileResolutions) }()
		go func() { defer wg.Done(); _ = repo.preferredResolution(profileCtx(5)) }()
	}
	wg.Wait()
}
