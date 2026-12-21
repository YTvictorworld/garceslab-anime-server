package debridstream

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/shared/eventbus"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func profileCtx(id int64) context.Context {
	return profiles.WithProfile(context.Background(), &profiles.Profile{ID: id})
}

// openedLink starts a direct stream of a chosen file and returns the link payload once the
// service answers.
func openedLink(t *testing.T, repo *Repository, provider *scriptedProvider, ws *recordingWS) ExternalPlayerLinkPayload {
	t.Helper()
	require.NoError(t, repo.StartStream(profileCtx(5), &StartStreamOptions{MediaId: 1, EpisodeNumber: 3, AniDBEpisode: "3",
		Torrent: charTorrent("aaa"), FileId: "7", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer}))
	waitFor(t, "the link request", func() bool { return provider.isWaiting("item-aaa") })
	close(provider.gate("item-aaa"))
	return linkPayload(t, ws)
}

// Garceslab Anime (subtitle translation): a start publishes "resolving" and, with the file it
// plays, "ready" on the bus, with the profile that asked; never the link.
func TestStreamStartPublishesResolvingAndReady(t *testing.T) {
	provider := newScriptedProvider()
	repo, ws, _ := newSessionTestRepo(t, provider)
	bus := eventbus.New(zerolog.Nop())
	t.Cleanup(bus.Close)
	repo.bus = bus
	resolving, err := eventbus.Subscribe(bus, eventbus.NewTopic[playback.StreamEvent](playback.StreamResolvingTopic), eventbus.Options{Name: "test"})
	require.NoError(t, err)
	ready, err := eventbus.Subscribe(bus, eventbus.NewTopic[playback.StreamEvent](playback.StreamReadyTopic), eventbus.Options{Name: "test"})
	require.NoError(t, err)

	link := openedLink(t, repo, provider, ws)

	select {
	case ev := <-resolving.C():
		assert.Equal(t, playback.StreamEvent{ClientID: "tv-a", ProfileID: 5, MediaID: 1, Episode: 3}, ev)
	case <-time.After(5 * time.Second):
		t.Fatal("no resolving event")
	}
	select {
	case ev := <-ready.C():
		assert.Equal(t, playback.StreamEvent{ClientID: "tv-a", ProfileID: 5, Provider: "torbox", InfoHash: "aaa", FileID: "7",
			MediaID: 1, Episode: 3}, ev)
	case <-time.After(5 * time.Second):
		t.Fatal("no ready event")
	}
	// Without the translation port, the link payload is as before.
	assert.Nil(t, link.SubtitleTranslation)
	data, err := json.Marshal(link)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "subtitleTranslation")
}

func TestLinkCarriesTheSubtitleTranslationState(t *testing.T) {
	provider := newScriptedProvider()
	repo, ws, _ := newSessionTestRepo(t, provider)
	var mu sync.Mutex
	var got subtranslate.FileRequest
	repo.SetSubtitleStatus(func(_ context.Context, req subtranslate.FileRequest) subtranslate.JobStatus {
		mu.Lock()
		got = req
		mu.Unlock()
		return subtranslate.JobStatus{State: subtranslate.StateTranslating, JobID: "j1", Progress: 10}
	})

	link := openedLink(t, repo, provider, ws)

	require.Equal(t, subtranslate.JobStatus{State: subtranslate.StateTranslating, JobID: "j1", Progress: 10}, link.SubtitleTranslation)
	data, err := json.Marshal(link)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"subtitleTranslation":{"state":"translating","jobId":"j1"`)
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, subtranslate.FileRequest{ProfileID: 5, ClientID: "tv-a", Provider: "torbox", InfoHash: "aaa", FileID: "7",
		MediaID: 1, Episode: 3, Position: -1}, got)
}

// A translation state that doesn't come in time is left out: the link isn't held up.
func TestSlowSubtitleTranslationStateIsLeftOut(t *testing.T) {
	setTestTune(t, func(tu *tunables) { tu.subtitleStatus = 30 * time.Millisecond })
	provider := newScriptedProvider()
	repo, ws, _ := newSessionTestRepo(t, provider)
	release := make(chan struct{})
	defer close(release)
	repo.SetSubtitleStatus(func(ctx context.Context, _ subtranslate.FileRequest) subtranslate.JobStatus {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return subtranslate.JobStatus{State: subtranslate.StateReady}
	})
	link := openedLink(t, repo, provider, ws)
	assert.Nil(t, link.SubtitleTranslation)
}

type fakePrepared struct {
	rel   *PreparedRelease
	taken atomic.Int32
}

func (f *fakePrepared) TakeRelease(ctx context.Context, mediaID, episode int) (*PreparedRelease, bool) {
	if f.rel == nil || profiles.IDFromContext(ctx) != 5 || mediaID != 1 || episode != 9 {
		return nil, false
	}
	f.taken.Add(1)
	return f.rel, true
}

func preparedTorrent(hash, providerID string) *PreparedRelease {
	return &PreparedRelease{providerID: providerID, t: playbackTorrent{
		torrent: &hibiketorrent.AnimeTorrent{Name: "prepared-" + hash, InfoHash: hash, MagnetLink: "magnet:?xt=urn:btih:" + hash},
		fileId:  "11", filepath: "/Show/Show - 09.mkv",
	}}
}

// startAutoSelect starts an auto-selected direct stream of episode 9 and returns how many times
// the search ran and the service's calls once the link is asked for.
func startAutoSelect(t *testing.T, prepared PreparedReleases) (int32, []string) {
	t.Helper()
	provider := newScriptedProvider()
	repo, _, _ := newSessionTestRepo(t, provider)
	var searches atomic.Int32
	repo.streamManager.findBest = func(context.Context, debrid.Provider, *anilist.CompleteAnime, int, func(string)) (*playbackTorrent, error) {
		searches.Add(1)
		return &playbackTorrent{torrent: charTorrent("searched"), fileId: "1"}, nil
	}
	repo.SetPreparedReleases(prepared)
	require.NoError(t, repo.StartStream(profileCtx(5), &StartStreamOptions{MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9",
		ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer, AutoSelect: true}))
	waitFor(t, "the link request", func() bool {
		for _, c := range provider.allCalls() {
			if len(c) > 19 && c[:19] == "GetTorrentStreamUrl" {
				return true
			}
		}
		return false
	})
	repo.CancelDirectStream("tv-a", &CancelStreamOptions{})
	return searches.Load(), provider.allCalls()
}

// #76: "Next" with auto-select uses the release prepared for the profile's episode: no second
// search, the service only adds it (it already has it) and gives the link.
func TestAutoSelectStartUsesThePreparedRelease(t *testing.T) {
	prepared := &fakePrepared{rel: preparedTorrent("prep", "torbox")}
	searches, calls := startAutoSelect(t, prepared)
	assert.Equal(t, int32(0), searches, "no search")
	assert.Equal(t, int32(1), prepared.taken.Load())
	assert.Equal(t, "AddTorrent hash=prep file=11", calls[0])
	assert.Equal(t, "GetTorrentStreamUrl id=item-prep file=11", calls[1])
}

func TestAutoSelectStartSearchesWithoutAPreparedRelease(t *testing.T) {
	searches, calls := startAutoSelect(t, &fakePrepared{})
	assert.Equal(t, int32(1), searches)
	assert.Equal(t, "AddTorrent hash=searched file=1", calls[0])

	searches, calls = startAutoSelect(t, nil)
	assert.Equal(t, int32(1), searches, "no preparation at all: as before")
	assert.Equal(t, "AddTorrent hash=searched file=1", calls[0])
}

func TestPreparedReleaseOfAnotherServiceIsNotUsed(t *testing.T) {
	searches, calls := startAutoSelect(t, &fakePrepared{rel: preparedTorrent("prep", "realdebrid")})
	assert.Equal(t, int32(1), searches)
	assert.Equal(t, "AddTorrent hash=searched file=1", calls[0])
}

// cachedProvider reports some hashes as cached.
type cachedProvider struct {
	scriptedProvider
	cached map[string]bool
}

func (p *cachedProvider) GetInstantAvailability(hashes []string) map[string]debrid.TorrentItemInstantAvailability {
	ret := map[string]debrid.TorrentItemInstantAvailability{}
	for _, h := range hashes {
		if p.cached[h] {
			ret[h] = debrid.TorrentItemInstantAvailability{}
		}
	}
	return ret
}

// A choice ahead runs the same search as a start, for the profile in ctx, silently (no status on
// any device), and adds nothing until AddRelease.
func TestPickReleaseAndAddRelease(t *testing.T) {
	provider := &cachedProvider{scriptedProvider: *newScriptedProvider(), cached: map[string]bool{"bbb": true}}
	repo, ws, _ := newSessionTestRepo(t, provider)
	var gotProfile int64
	var silent bool
	repo.streamManager.findBest = func(ctx context.Context, _ debrid.Provider, media *anilist.CompleteAnime, episode int, onProgress func(string)) (*playbackTorrent, error) {
		gotProfile, silent = profiles.IDFromContext(ctx), silentStatus(ctx)
		assert.Equal(t, 2, media.GetID())
		assert.Equal(t, 5, episode)
		assert.Nil(t, onProgress)
		return &playbackTorrent{torrent: charTorrent("bbb"), fileId: "4", filepath: "/Show - 05.mkv"}, nil
	}
	pick, err := repo.PickRelease(profileCtx(5), 2, 5)
	require.NoError(t, err)
	assert.Equal(t, int64(5), gotProfile)
	assert.True(t, silent, "the auto-select status goes to no device")
	assert.True(t, pick.Found)
	assert.True(t, pick.Cached)
	assert.Equal(t, "torbox", pick.ProviderID)
	assert.Equal(t, "bbb", pick.InfoHash)
	assert.Equal(t, "4", pick.FileID)
	assert.Equal(t, "/Show - 05.mkv", pick.FilePath)
	assert.Empty(t, provider.allCalls(), "nothing added")
	assert.Empty(t, ws.all(), "nothing sent to any device")

	require.NoError(t, repo.AddRelease(context.Background(), pick.Release))
	assert.Equal(t, []string{"AddTorrent hash=bbb file=4"}, provider.allCalls())
	assert.Error(t, repo.AddRelease(context.Background(), nil))
}

func TestPickReleaseOfAnUnknownAnimeFails(t *testing.T) {
	repo, _, _ := newSessionTestRepo(t, newScriptedProvider())
	_, err := repo.PickRelease(profileCtx(5), 404, 1)
	assert.ErrorIs(t, err, errNoMedia)
	_, _, err = repo.NextEpisodeInfo(profileCtx(5), 404)
	assert.ErrorIs(t, err, errNoMedia)
}

func TestNextEpisodeInfo(t *testing.T) {
	repo, _, _ := newSessionTestRepo(t, newScriptedProvider())
	twelve := 12
	media := &anilist.CompleteAnime{ID: 50, Episodes: &twelve, NextAiringEpisode: &anilist.CompleteAnime_NextAiringEpisode{Episode: 6}}
	repo.completeAnimeCache.Set(50, media)
	total, next, err := repo.NextEpisodeInfo(context.Background(), 50)
	require.NoError(t, err)
	assert.Equal(t, 12, total)
	assert.Equal(t, 6, next)

	repo.completeAnimeCache.Set(51, &anilist.CompleteAnime{ID: 51})
	total, next, err = repo.NextEpisodeInfo(context.Background(), 51)
	require.NoError(t, err)
	assert.Equal(t, -1, total, "unknown count")
	assert.Equal(t, 0, next)
}

// The selection key changes with the profile's TV languages, so a choice made before a change
// isn't used.
func TestSelectionKeyFollowsTheLanguages(t *testing.T) {
	repo, _, _ := newSessionTestRepo(t, newScriptedProvider())
	subs := "spa"
	repo.SetTrackPreference(func(context.Context) (string, string, string, bool) { return subs, "", "signs", true })
	a := repo.SelectionKey(profileCtx(5))
	assert.Equal(t, a, repo.SelectionKey(profileCtx(5)), "stable")
	subs = "eng"
	assert.NotEqual(t, a, repo.SelectionKey(profileCtx(5)))
}

func TestSilentStatusContext(t *testing.T) {
	assert.False(t, silentStatus(context.Background()))
	assert.True(t, silentStatus(withSilentStatus(context.Background())))
	_ = events.ExternalPlayerOpenURL
}
