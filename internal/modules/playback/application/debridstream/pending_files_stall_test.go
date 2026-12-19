package debridstream

// The stall cutoff of the wait for the file list of a release added without it (plan §4.6 bis):
// the wait gives up when the download the service reports stops moving, not at a fixed limit.
// Fake provider, no debrid service; the waits are shortened through the start policy.

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/domain"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// statusProvider is pendingProvider that also tells the download progress, as TorBox does
// (debrid.AddedTorrentStatusReader): done(n) is the fraction reported at the n-th read.
type statusProvider struct {
	pendingProvider
	done  func(read int) float64
	state func(read int) string // nil: "downloading"
	speed func(read int) int64  // nil: 0
	peers func(read int) int    // nil: 0
}

func (p *statusProvider) AddedTorrentStatus(id string) (*debrid.AddedTorrentStatus, error) {
	info, err := p.AddedTorrentFiles(id)
	if err != nil {
		return nil, err
	}
	hash := strings.TrimPrefix(id, "item-")
	p.pmu.Lock()
	n := p.reads[hash]
	p.pmu.Unlock()
	done := p.done(n)
	state, speed := "downloading", int64(0)
	if p.state != nil {
		state = p.state(n)
	}
	if p.speed != nil {
		speed = p.speed(n)
	}
	peers := 0
	if p.peers != nil {
		peers = p.peers(n)
	}
	return &debrid.AddedTorrentStatus{Info: info, State: state, Done: done, DownloadedBytes: int64(done * 1000), Seeders: 1, Peers: peers, DownloadSpeed: speed}, nil
}

func stallTune(t *testing.T, stall, limit time.Duration) {
	setTestTune(t, func(tu *tunables) {
		tu.pendingFilesPoll, tu.pendingFilesStall, tu.pendingFilesLimit = 10*time.Millisecond, stall, limit
		tu.pendingFilesSlowPhaseStall = time.Minute
	})
}

// Review of #289: phases where the fraction doesn't move although the release is fine must not
// be cut at the stall window. Each start below lasts 4 to 8 stall windows, then plays.
func TestManualSelection_PhasesWithoutVisibleProgressAreNotCut(t *testing.T) {
	tests := []struct {
		name  string
		done  func(int) float64
		state func(int) string
		speed func(int) int64
	}{
		{
			// TorBox refreshes or rounds the fraction slowly; bytes are coming (speed > 0).
			name:  "a big pack whose fraction moves slower than the stall window",
			done:  func(int) float64 { return 0.37 },
			speed: func(int) int64 { return 250_000 },
		},
		{
			// metaDL with no seeder yet: nothing moves until the metadata is found.
			name:  "fetching the metadata",
			done:  func(int) float64 { return 0 },
			state: func(int) string { return "metaDL" },
		},
		{
			// The download is finished but the service is still processing it: 100 %, no files.
			name:  "processing the finished download",
			done:  func(int) float64 { return 1 },
			state: func(int) string { return "completed" },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stallTune(t, 50*time.Millisecond, time.Minute)
			provider := &statusProvider{
				pendingProvider: pendingProvider{
					waitProvider: waitProvider{ready: map[string]bool{"nia": true}},
					files:        map[string][]*debrid.TorrentItemFile{"nia": {torboxFile("nia.mkv", 0)}},
					after:        30, // ~300 ms without visible progress, six stall windows
				},
				done: tt.done, state: tt.state, speed: tt.speed,
			}
			repo, ws, _ := newSessionTestRepo(t, provider)

			require.NoError(t, repo.StartStream(context.Background(), manualStart("nia", niaMeGusta, nil)))

			link := linkPayload(t, ws)
			assert.Equal(t, "https://cdn.invalid/item-nia/episode.mkv", link.Url)
			for _, m := range streamMessages(ws) {
				assert.NotContains(t, m, "stopped")
			}
		})
	}
}

// The slow phases still have a bound: a torrent whose metadata never comes is cut at the longer
// window, not at the ceiling.
func TestManualSelection_MetadataThatNeverComesIsCutAtTheLongerWindow(t *testing.T) {
	stallTune(t, 50*time.Millisecond, time.Minute)
	setTestTune(t, func(tu *tunables) { tu.pendingFilesSlowPhaseStall = 150 * time.Millisecond })
	provider := &statusProvider{
		pendingProvider: pendingProvider{
			waitProvider: waitProvider{ready: map[string]bool{"nia": true}},
			files:        map[string][]*debrid.TorrentItemFile{"nia": {torboxFile("x.mkv", 0)}},
			after:        1 << 30,
		},
		done:  func(int) float64 { return 0 },
		state: func(int) string { return "metaDL" },
	}
	repo, ws, _ := newSessionTestRepo(t, provider)

	require.NoError(t, repo.StartStream(context.Background(), manualStart("nia", niaMeGusta, nil)))

	waitForMessage(t, ws, "The download stopped: no progress for 150ms (at 0%). Try another release.")
}

// Before: a release picked by hand whose download stopped (no one sharing it) kept the start,
// and the device's stream slot, waiting for a fixed 10 min before failing with "the release's
// files were not found within 10m0s". Now the start gives up once the download made no progress
// for the stall window, goes through the stalled state and tells the client in plain words.
func TestManualSelection_StalledDownloadGivesUpAtTheStall(t *testing.T) {
	stallTune(t, 100*time.Millisecond, time.Minute) // the ceiling is far: only the stall can end it
	provider := &statusProvider{
		pendingProvider: pendingProvider{
			waitProvider: waitProvider{ready: map[string]bool{"nia": true}},
			files:        map[string][]*debrid.TorrentItemFile{"nia": {torboxFile("x.mkv", 0)}},
			after:        1 << 30,
		},
		done: func(int) float64 { return 0.12 }, // stuck at 12%
	}
	repo, ws, _ := newSessionTestRepo(t, provider)
	rec := &runRecorder{}
	repo.streamManager.onStartRun = rec.add

	require.NoError(t, repo.StartStream(context.Background(), manualStart("nia", niaMeGusta, nil)))

	waitForMessage(t, ws, "The download stopped: no progress for 100ms (at 12%). Try another release.")
	assert.Equal(t, []string{"nia"}, provider.addedHashes())
	assert.Empty(t, provider.streamedFile("item-nia"), "no stream link asked without a file")
	waitFor(t, "the start to fail", func() bool { return rec.last().state() == domain.StartFailed })
	states := statesOf(rec.last())
	assert.Equal(t, []domain.StartState{sAdding, sDown, sChoose, sStalled, sFailed}, states)
	steps := rec.last().steps()
	assert.Equal(t, "the download stopped: no progress for 100ms (at 12%)", steps[len(steps)-1].Reason)
}

// A slow download that keeps moving isn't cut, however longer than the stall window it takes:
// the files come and the episode plays.
func TestManualSelection_SlowDownloadThatKeepsMovingIsNotCut(t *testing.T) {
	stallTune(t, 50*time.Millisecond, time.Minute)
	provider := &statusProvider{
		pendingProvider: pendingProvider{
			waitProvider: waitProvider{ready: map[string]bool{"nia": true}},
			files:        map[string][]*debrid.TorrentItemFile{"nia": {torboxFile(niaMeGusta+"/"+niaMeGusta+".mkv", 0)}},
			after:        40, // ~400 ms of downloading, eight stall windows
		},
		done: func(n int) float64 { return float64(n) / 50 }, // a little more at every read
	}
	repo, ws, _ := newSessionTestRepo(t, provider)

	require.NoError(t, repo.StartStream(context.Background(), manualStart("nia", niaMeGusta, nil)))

	link := linkPayload(t, ws)
	assert.Equal(t, "https://cdn.invalid/item-nia/episode.mkv", link.Url)
	for _, m := range streamMessages(ws) {
		assert.NotContains(t, m, "Failed")
		assert.NotContains(t, m, "stopped")
	}
}

// "Wait for the release with my language" with a pending file list whose download stalls: the
// start gives up on it at the stall (not at the language wait's limit) and plays the fallback.
func TestLanguageWait_PendingFileListStallFallsBack(t *testing.T) {
	stallTune(t, 100*time.Millisecond, time.Minute)
	t.Setenv(LanguageWaitEnvVar, "15m") // only the stall can end the wait
	provider := &statusProvider{
		pendingProvider: pendingProvider{
			waitProvider: waitProvider{ready: map[string]bool{"varyg": true}},
			files:        map[string][]*debrid.TorrentItemFile{"kotopi": {torboxFile("kotopi.mkv", 0)}},
			after:        1 << 30,
		},
		done: func(int) float64 { return 0.05 },
	}
	repo, ws, _ := newSessionTestRepo(t, provider)
	rec := &runRecorder{}
	repo.streamManager.onStartRun = rec.add
	repo.streamManager.findBest = pendingSpanishWithFallback

	require.NoError(t, repo.StartStream(context.Background(), &StartStreamOptions{
		MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", ClientId: "tv-a",
		PlaybackType: PlaybackTypeExternalPlayer, AutoSelect: true,
	}))

	link := linkPayload(t, ws)
	assert.Equal(t, "https://cdn.invalid/item-varyg/episode.mkv", link.Url)
	assert.Equal(t, []string{"kotopi", "varyg"}, provider.addedHashes())
	waitFor(t, "the start to be ready", func() bool { return rec.last().state() == domain.StartReady })
	assert.Equal(t, []domain.StartState{sAdding, sDown, sChoose, sStalled, sAdding, sLink, sReady}, statesOf(rec.last()))
}

// pendingSpanishWithFallback is the auto-select of a waited-for Spanish release whose file list
// is pending, with an instantly available English fallback.
func pendingSpanishWithFallback(context.Context, debrid.Provider, *anilist.CompleteAnime, int, func(string)) (*playbackTorrent, error) {
	return &playbackTorrent{
		torrent:      &hibiketorrent.AnimeTorrent{Name: waitSpanish, InfoHash: "kotopi", MagnetLink: "magnet:?xt=urn:btih:kotopi"},
		pendingFiles: true,
		fallback: &playbackTorrent{
			torrent: &hibiketorrent.AnimeTorrent{Name: waitEnglish, InfoHash: "varyg", MagnetLink: "magnet:?xt=urn:btih:varyg"},
			fileId:  "varyg.mkv",
		},
		waitLanguage: "Spanish",
	}, nil
}

// Review of #289: while a release added without its file list downloads, the client sees its
// progress ("Downloading… 37%"), without the service's name; before, only "Waiting for the
// release's files…" for minutes.
func TestManualSelection_UncachedDownloadShowsItsProgress(t *testing.T) {
	stallTune(t, time.Second, time.Minute)
	provider := &statusProvider{
		pendingProvider: pendingProvider{
			waitProvider: waitProvider{ready: map[string]bool{"nia": true}},
			files:        map[string][]*debrid.TorrentItemFile{"nia": {torboxFile("nia.mkv", 0)}},
			after:        4,
		},
		done: func(n int) float64 { return float64(n) * 0.185 }, // 18 %, 37 %, 55 %, 74 %
	}
	repo, ws, _ := newSessionTestRepo(t, provider)

	require.NoError(t, repo.StartStream(context.Background(), manualStart("nia", niaMeGusta, nil)))

	linkPayload(t, ws)
	msgs := streamMessages(ws)
	assert.Contains(t, msgs, "Waiting for the release's files…")
	assert.Contains(t, msgs, "Downloading… 18%")
	assert.Contains(t, msgs, "Downloading… 37%")
	assert.Contains(t, msgs, "Downloading… 74%")
	for _, m := range msgs {
		assertNeutral(t, "a debrid-stream-state message", m)
	}
}

// Final review of #289: a dead torrent whose peer count oscillates (3, 2, 3, 4…) without a byte
// coming kept resetting the stall and waited for the 2 h ceiling. Weak signs alone now keep the
// wait going only up to the no-data limit.
func TestManualSelection_OscillatingPeersWithoutBytesAreCutAtTheNoDataLimit(t *testing.T) {
	stallTune(t, 50*time.Millisecond, time.Minute)
	setTestTune(t, func(tu *tunables) { tu.pendingFilesNoDataLimit = 200 * time.Millisecond })
	provider := &statusProvider{
		pendingProvider: pendingProvider{
			waitProvider: waitProvider{ready: map[string]bool{"nia": true}},
			files:        map[string][]*debrid.TorrentItemFile{"nia": {torboxFile("x.mkv", 0)}},
			after:        1 << 30,
		},
		done:  func(int) float64 { return 0.12 },
		peers: func(n int) int { return []int{3, 2, 3, 4}[n%4] },
	}
	repo, ws, _ := newSessionTestRepo(t, provider)

	require.NoError(t, repo.StartStream(context.Background(), manualStart("nia", niaMeGusta, nil)))

	waitForMessage(t, ws, "The download stopped: nothing downloaded for 200ms (at 12%). Try another release.")
}
