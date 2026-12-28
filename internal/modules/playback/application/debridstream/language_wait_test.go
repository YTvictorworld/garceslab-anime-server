package debridstream

// Tests for #54: a stream start waiting for an uncached release with the
// profile's subtitle language gives up after a limit or a stall and starts the
// best instantly available release instead. Fake provider, no debrid service.

import (
	"context"
	"fmt"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// waitProvider is TorBox-like: "item-<hash>" of a hash in ready gets a link at
// once; any other reports progress (growing when grow is set) until cancelled.
type waitProvider struct {
	fakeDebridProvider
	ready map[string]bool
	grow  bool

	mu    sync.Mutex
	added []string
}

func (p *waitProvider) GetSettings() debrid.Settings {
	return debrid.Settings{ID: "torbox", Name: "TorBox"}
}

func (p *waitProvider) AddTorrent(opts debrid.AddTorrentOptions) (string, error) {
	p.mu.Lock()
	p.added = append(p.added, opts.InfoHash)
	p.mu.Unlock()
	return "item-" + opts.InfoHash, nil
}

func (p *waitProvider) addedHashes() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.added...)
}

func (p *waitProvider) GetTorrentStreamUrl(ctx context.Context, opts debrid.StreamTorrentOptions, itemCh chan debrid.TorrentItem) (string, error) {
	if p.ready[strings.TrimPrefix(opts.ID, "item-")] {
		return "https://cdn.invalid/" + opts.ID + "/episode.mkv", nil
	}
	pct := 5
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
			if p.grow && pct < 99 {
				pct++
			}
			select {
			case itemCh <- debrid.TorrentItem{Name: opts.ID, CompletionPercentage: pct}:
			default:
			}
		}
	}
}

const (
	waitSpanish = "[kotopi] Show - 09 (WEB 1080p) (sub. español)"
	waitEnglish = "Show.S01E09.1080p.ADN.WEB-DL.AAC2.0.H.264-VARYG.mkv"
)

// startWaiting starts an auto-selected stream whose pick is the uncached
// Spanish release with the cached English one as fallback.
func startWaiting(t *testing.T, provider *waitProvider, withFallback bool) *recordingWS {
	t.Helper()
	repo, ws, _ := newSessionTestRepo(t, provider)
	repo.streamManager.findBest = func(ctx context.Context, _ debrid.Provider, _ *anilist.CompleteAnime, _ int, _ func(string)) (*playbackTorrent, error) {
		pt := &playbackTorrent{
			torrent: &hibiketorrent.AnimeTorrent{Name: waitSpanish, InfoHash: "kotopi", MagnetLink: "magnet:?xt=urn:btih:kotopi"},
			fileId:  "kotopi.mkv",
		}
		if withFallback {
			pt.fallback = &playbackTorrent{
				torrent: &hibiketorrent.AnimeTorrent{Name: waitEnglish, InfoHash: "varyg", MagnetLink: "magnet:?xt=urn:btih:varyg"},
				fileId:  "varyg.mkv",
			}
			pt.waitLanguage = "Spanish"
		}
		return pt, nil
	}
	require.NoError(t, repo.StartStream(context.Background(), &StartStreamOptions{
		MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", ClientId: "tv-a",
		PlaybackType: PlaybackTypeExternalPlayer, AutoSelect: true,
	}))
	return ws
}

func streamMessages(ws *recordingWS) []string {
	var out []string
	for _, e := range ws.all() {
		if st, ok := e.payload.(StreamState); ok && e.kind == events.DebridStreamState {
			out = append(out, st.Message)
		}
	}
	return out
}

func linkPayload(t *testing.T, ws *recordingWS) ExternalPlayerLinkPayload {
	t.Helper()
	waitFor(t, "the stream link", func() bool { _, ok := ws.openURL("tv-a"); return ok })
	for _, e := range ws.all() {
		if e.client == "tv-a" && e.kind == events.ExternalPlayerOpenURL {
			return e.payload.(ExternalPlayerLinkPayload)
		}
	}
	t.Fatal("no link")
	return ExternalPlayerLinkPayload{}
}

func setStall(t *testing.T, d time.Duration) {
	setTestTune(t, func(tu *tunables) { tu.languageStall = d })
}

func TestLanguageWait_StallFallsBack(t *testing.T) {
	setStall(t, 200*time.Millisecond)
	provider := &waitProvider{ready: map[string]bool{"varyg": true}} // kotopi stays at 5%
	ws := startWaiting(t, provider, true)

	p := linkPayload(t, ws)
	require.NotNil(t, p.Torrent)
	assert.Equal(t, "varyg", p.Torrent.InfoHash, "the instant release starts after the stall")
	assert.Equal(t, "varyg.mkv", p.FileId)
	assert.Contains(t, p.Url, "item-varyg")
	assert.Equal(t, []string{"kotopi", "varyg"}, provider.addedHashes())

	msgs := streamMessages(ws)
	assert.Contains(t, msgs, "Downloading the Spanish release… 0%")
	assert.Contains(t, msgs, "Downloading the Spanish release… 5%")
	assert.Contains(t, msgs, "Spanish release not ready, starting another release…")
	for _, m := range msgs {
		assert.NotContains(t, m, "cdn.invalid", "no links in status texts")
	}
}

func TestLanguageWait_LimitFallsBack(t *testing.T) {
	setStall(t, time.Minute)
	t.Setenv(LanguageWaitEnvVar, "300ms")
	provider := &waitProvider{ready: map[string]bool{"varyg": true}, grow: true} // progress, never ready
	start := time.Now()
	ws := startWaiting(t, provider, true)

	p := linkPayload(t, ws)
	assert.Equal(t, "varyg", p.Torrent.InfoHash)
	assert.GreaterOrEqual(t, time.Since(start), 300*time.Millisecond, "progress keeps the wait going until the limit")
	assert.Less(t, time.Since(start), 3*time.Second)
}

func TestLanguageWait_ReadyInTimeNoFallback(t *testing.T) {
	setStall(t, 200*time.Millisecond)
	provider := &waitProvider{ready: map[string]bool{"kotopi": true, "varyg": true}}
	ws := startWaiting(t, provider, true)

	p := linkPayload(t, ws)
	assert.Equal(t, "kotopi", p.Torrent.InfoHash)
	assert.Equal(t, []string{"kotopi"}, provider.addedHashes(), "the fallback is never added")
	assert.NotContains(t, streamMessages(ws), "Spanish release not ready, starting another release…")
}

func TestLanguageWait_WithoutFallbackWaitsAsBefore(t *testing.T) {
	setStall(t, 100*time.Millisecond)
	provider := &waitProvider{ready: map[string]bool{}}
	ws := startWaiting(t, provider, false)

	time.Sleep(400 * time.Millisecond)
	_, linked := ws.openURL("tv-a")
	assert.False(t, linked, "no fallback: still waiting, as any uncached torrent")
	assert.Equal(t, []string{"kotopi"}, provider.addedHashes())
	msgs := streamMessages(ws)
	assert.Contains(t, msgs, "Downloading torrent: 5%")
	for _, m := range msgs {
		assert.NotContains(t, m, "Waiting for")
	}
}

func TestLanguageWait_Unit(t *testing.T) {
	t.Run("progress resets the stall timer", func(t *testing.T) {
		w := newLanguageWait(context.Background(), time.Minute, 150*time.Millisecond)
		defer w.stop()
		for i := 0; i < 6; i++ {
			w.progress(i)
			time.Sleep(50 * time.Millisecond)
		}
		_, gaveUp := w.gaveUp()
		assert.False(t, gaveUp)
		<-w.ctx.Done()
		reason, gaveUp := w.gaveUp()
		assert.True(t, gaveUp)
		assert.Equal(t, "no download progress for 150ms (at 5%)", reason)
	})
	t.Run("a cancelled stream is not a give-up", func(t *testing.T) {
		parent, cancel := context.WithCancel(context.Background())
		w := newLanguageWait(parent, time.Minute, time.Minute)
		defer w.stop()
		cancel()
		<-w.ctx.Done()
		_, gaveUp := w.gaveUp()
		assert.False(t, gaveUp)
	})
	t.Run("limit", func(t *testing.T) {
		w := newLanguageWait(context.Background(), 100*time.Millisecond, time.Minute)
		defer w.stop()
		<-w.ctx.Done()
		reason, gaveUp := w.gaveUp()
		assert.True(t, gaveUp)
		assert.Contains(t, reason, "not ready after")
	})
	t.Run("env var", func(t *testing.T) {
		for v, want := range map[string]time.Duration{"": 3 * time.Minute, "90s": 90 * time.Second, "nope": 3 * time.Minute, "-1s": 3 * time.Minute, "2h": 15 * time.Minute} {
			t.Setenv(LanguageWaitEnvVar, v)
			assert.Equal(t, want, languageWaitLimit(), fmt.Sprintf("%q", v))
		}
	})
	t.Run("status text", func(t *testing.T) {
		assert.Equal(t, "Downloading the Spanish release… 37%", waitingMessage("Spanish", 37), "never the service's name")
		assert.Equal(t, "the debrid service", providerName("torbox"), "the logs never name it either (#100)")
		assert.Equal(t, "the debrid service", providerName("realdebrid"))
	})
}
