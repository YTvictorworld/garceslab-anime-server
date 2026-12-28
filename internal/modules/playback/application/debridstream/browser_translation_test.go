package debridstream

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	subtranslate "seanime/internal/modules/subtranslate/contracts"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#376 with #385): a browser that plays the file as it is, or converted, gets
// the file's Spanish translation state too, only the client that started the stream, bound to
// the stream (its slot): a stream stopped before the answer gets nothing.

// translationStatus records the translation requests and answers with a job.
type translationStatus struct {
	mu   sync.Mutex
	reqs []subtranslate.FileRequest
}

func (ts *translationStatus) status(_ context.Context, req subtranslate.FileRequest) subtranslate.JobStatus {
	ts.mu.Lock()
	ts.reqs = append(ts.reqs, req)
	ts.mu.Unlock()
	return subtranslate.JobStatus{State: subtranslate.StateTranslating, JobID: "j1",
		Track: &subtranslate.Track{Number: 90001, Title: "Español latino (traducción automática)", Lang: "es-419"}}
}

func (ts *translationStatus) requests() []subtranslate.FileRequest {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return append([]subtranslate.FileRequest(nil), ts.reqs...)
}

func TestBrowserStartGetsTheTranslationState(t *testing.T) {
	cases := map[string]struct {
		answer   BrowserChosen
		active   string
		wantCall string
	}{
		"direct":    {answer: BrowserChosen{Direct: true}, active: "laptop", wantCall: "PlayDebridStream"},
		"converted": {answer: BrowserChosen{SessionID: "s1", PlayURL: "/api/v1/playback/hls/s1/master.m3u8?token=T"}, wantCall: "WatchHLS client=laptop"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ts := &translationStatus{}
			s, player, _ := runBrowserStartSetup(t, &fakeBrowserSessions{answer: tc.answer}, tc.active, nil, nil, func(r *Repository) {
				r.SetSubtitleStatus(ts.status)
			})
			require.Contains(t, strings.Join(player.all(), "\n"), tc.wantCall)

			waitFor(t, "the translation state", func() bool { return len(nativeTranslationEvents(s.ws)) == 1 })
			time.Sleep(50 * time.Millisecond)
			evs := nativeTranslationEvents(s.ws)
			require.Len(t, evs, 1, "sent once")
			require.Equal(t, "laptop", evs[0].client, "only the client that started the stream, never broadcast")
			payload := evs[0].payload.(NativePlayerSubtitleTranslationPayload)
			require.Equal(t, 1, payload.MediaId)
			require.Equal(t, 1, payload.EpisodeNumber)

			reqs := ts.requests()
			require.NotEmpty(t, reqs)
			last := reqs[len(reqs)-1]
			require.Equal(t, "laptop", last.ClientID)
			require.EqualValues(t, 5, last.ProfileID)
			require.Equal(t, charTorrent("br").InfoHash, last.InfoHash)
			require.Equal(t, "1", last.FileID)
			require.Equal(t, -1.0, float64(last.Position))
		})
	}
}

// A browser start that failed (no way to play it here) announces nothing.
func TestFailedBrowserStartAnnouncesNoTranslation(t *testing.T) {
	ts := &translationStatus{}
	s, player, states := runBrowserStartSetup(t, &fakeBrowserSessions{err: errors.New("This release can't play on this device. Pick another release.")}, "", nil, nil, func(r *Repository) {
		r.SetSubtitleStatus(ts.status)
	})
	require.Contains(t, strings.Join(player.all(), "\n"), "AbortOpening client=laptop")
	require.NotEmpty(t, states)
	time.Sleep(50 * time.Millisecond)
	require.Empty(t, nativeTranslationEvents(s.ws))
}

// The announcement is bound to the stream: the device's stream stopping before the answer (it
// left the player, or a newer stream replaced it) cancels the request and sends nothing, on both
// browser paths.
func TestBrowserTranslationStateEndsWithTheStream(t *testing.T) {
	cases := map[string]struct {
		answer BrowserChosen
		active string
	}{
		"direct":    {answer: BrowserChosen{Direct: true}, active: "laptop"},
		"converted": {answer: BrowserChosen{SessionID: "s1", PlayURL: "/p"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			called := make(chan struct{})
			cancelled := make(chan struct{})
			var once sync.Once
			s, _, _ := runBrowserStartSetup(t, &fakeBrowserSessions{answer: tc.answer}, tc.active, nil, nil, func(r *Repository) {
				r.SetSubtitleStatus(func(ctx context.Context, _ subtranslate.FileRequest) subtranslate.JobStatus {
					once.Do(func() { close(called) })
					select {
					case <-ctx.Done():
						close(cancelled)
					case <-time.After(10 * time.Second):
					}
					return subtranslate.JobStatus{State: subtranslate.StateTranslating, JobID: "late"}
				})
			})
			select {
			case <-called:
			case <-time.After(5 * time.Second):
				t.Fatal("the translation state was never asked")
			}
			s.repo.CancelStreamFor("laptop", &CancelStreamOptions{})
			select {
			case <-cancelled:
			case <-time.After(5 * time.Second):
				t.Fatal("the stream stopped but its translation request goes on")
			}
			time.Sleep(50 * time.Millisecond)
			require.Empty(t, nativeTranslationEvents(s.ws))
		})
	}
}

// #384 on #376's browser path: "no release of this episode" closes only the starting browser's
// player (abort-open is client-scoped), with the text the web's episode not found card knows.
func TestBrowserStartWithoutReleaseAbortsOnlyItsPlayer(t *testing.T) {
	repo, _, _ := newSessionTestRepo(t, newFlowProvider())
	player := &browserPlayer{fakePlayer: &fakePlayer{open: true}}
	repo.directStreamManager = player
	repo.browserSessions = &fakeBrowserSessions{}
	repo.streamManager.findBest = func(context.Context, debrid.Provider, *anilist.CompleteAnime, int, func(string)) (*playbackTorrent, error) {
		return nil, errors.New("no torrents found, please select manually")
	}
	err := repo.StartStream(context.Background(), &StartStreamOptions{MediaId: 1, EpisodeNumber: 3, AniDBEpisode: "3",
		ClientId: "laptop", PlaybackType: PlaybackTypeBrowser, AutoSelect: true})
	require.Error(t, err)
	var aborts []string
	for _, c := range player.all() {
		if strings.HasPrefix(c, "AbortOpening ") {
			aborts = append(aborts, c)
		}
	}
	require.Len(t, aborts, 1)
	require.Contains(t, aborts[0], "client=laptop")
	require.Contains(t, strings.ToLower(aborts[0]), "no torrents found")
}

// The TV's direct play (the link) records the file it plays, so its OCR tracks of image subtitles
// are listed for it (GET /playback/ocr without a session), as for a browser start; another
// client has none.
func TestDirectPlayLinkRecordsThePlayingFile(t *testing.T) {
	provider := newScriptedProvider()
	repo, ws, _ := newSessionTestRepo(t, provider)
	_, ok := repo.PlayingFile("tv-a")
	require.False(t, ok)

	openedLink(t, repo, provider, ws)

	f, ok := repo.PlayingFile("tv-a")
	require.True(t, ok, "the TV's direct play has a playing file")
	require.Equal(t, "aaa", f.InfoHash)
	require.Equal(t, "7", f.FileID)
	require.NotEmpty(t, f.Provider)
	_, ok = repo.PlayingFile("web")
	require.False(t, ok)
}

// The relayed stream (the built-in player, or the TV's fallback after a failed direct play)
// records its file too.
func TestRelayedStreamRecordsThePlayingFile(t *testing.T) {
	provider := newScriptedProvider()
	repo, _, _ := newSessionTestRepo(t, provider)
	startNative(t, repo, provider, "bbb")
	waitFor(t, "the playing file", func() bool { _, ok := repo.PlayingFile("web"); return ok })
	f, _ := repo.PlayingFile("web")
	require.Equal(t, "bbb", f.InfoHash)
	require.Equal(t, "7", f.FileID)
}
