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
	done func(read int) float64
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
	return &debrid.AddedTorrentStatus{Info: info, State: "downloading", Done: done, DownloadedBytes: int64(done * 1000), Seeders: 1}, nil
}

func stallTune(t *testing.T, stall, limit time.Duration) {
	setTestTune(t, func(tu *tunables) {
		tu.pendingFilesPoll, tu.pendingFilesStall, tu.pendingFilesLimit = 10*time.Millisecond, stall, limit
	})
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
