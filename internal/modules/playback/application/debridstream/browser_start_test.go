package debridstream

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/playback/domain"

	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// browserPlayer is the direct stream manager with the browser's part (#100).
type browserPlayer struct {
	*fakePlayer
	activeClient string
}

func (b *browserPlayer) ActiveClient() (string, bool) { return b.activeClient, b.activeClient != "" }
func (b *browserPlayer) ShowOpening(clientId, step string) {
	b.rec(fmt.Sprintf("ShowOpening client=%s step=%q", clientId, step))
}
func (b *browserPlayer) AbortOpening(clientId string, err error) {
	b.rec(fmt.Sprintf("AbortOpening client=%s err=%v", clientId, err))
}
func (b *browserPlayer) WatchHLS(opts WatchHLSOptions) error {
	b.rec(fmt.Sprintf("WatchHLS client=%s session=%s url=%s episode=%s", opts.ClientID, opts.SessionID, opts.PlayURL, opts.AnidbEpisode))
	return nil
}

type fakeBrowserSessions struct {
	mu      sync.Mutex
	choices []BrowserChoice
	answer  BrowserChosen
	err     error
	ended   []string
}

func (f *fakeBrowserSessions) Choose(_ context.Context, c BrowserChoice) (BrowserChosen, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.choices = append(f.choices, c)
	return f.answer, f.err
}
func (f *fakeBrowserSessions) End(id, client string) {
	f.mu.Lock()
	f.ended = append(f.ended, id+"/"+client)
	f.mu.Unlock()
}

// runBrowserStart runs a "browser" start to its end and returns the player's calls, the start's
// states and the choice the sessions got.
func runBrowserStart(t *testing.T, sessions *fakeBrowserSessions, active string) ([]string, []domain.StartState, BrowserChoice) {
	t.Helper()
	var out strings.Builder
	s := newFlowScenario(t, &out, "browser", nil)
	s.repo.provider = mo.Some[debrid.Provider](s.flow)
	player := &browserPlayer{fakePlayer: &fakePlayer{open: true}, activeClient: active}
	s.player = player.fakePlayer
	s.repo.directStreamManager = player
	s.repo.browserSessions = sessions
	rec := &runRecorder{}
	s.repo.streamManager.onStartRun = rec.add
	profile := domain.ClientProfile{Preset: domain.PresetBrowser, HLS: domain.HLSMSE}
	s.start(&StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("br"), FileId: "1",
		ClientId: "laptop", PlaybackType: PlaybackTypeBrowser, ClientProfile: &profile, Quality: "720p", Network: "tailnet"})
	s.settle("item-br")
	close(s.provider.gate("item-br"))
	waitFor(t, "the start's end", func() bool {
		run := rec.last()
		return run != nil && (run.state() == domain.StartReady || run.state().Ended())
	})
	var states []domain.StartState
	for _, st := range rec.last().steps() {
		states = append(states, st.To)
	}
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	require.Len(t, sessions.choices, 1)
	return player.all(), states, sessions.choices[0]
}

func lastStates(states []domain.StartState, n int) []domain.StartState {
	if len(states) < n {
		return states
	}
	return states[len(states)-n:]
}

// A browser that can't play the file as it is gets its playback session's playlist: the start
// goes through choosing_path, the player is never asked to stop the relayed stream.
func TestBrowserStartPlaysTheSession(t *testing.T) {
	sessions := &fakeBrowserSessions{answer: BrowserChosen{SessionID: "s1", PlayURL: "/api/v1/playback/hls/s1/master.m3u8?token=T", Reason: "The audio is E-AC-3; the server converts it to AAC"}}
	calls, states, choice := runBrowserStart(t, sessions, "")
	require.Equal(t, []domain.StartState{domain.StartChoosingPath, domain.StartReady}, lastStates(states, 2))
	require.Equal(t, "laptop", choice.ClientID)
	require.Equal(t, "720p", choice.Quality)
	require.Equal(t, "tailnet", choice.Network)
	require.True(t, choice.AllowDirect)
	require.Contains(t, choice.Link, "episode.mkv")
	joined := strings.Join(calls, "\n")
	require.Contains(t, joined, "WatchHLS client=laptop session=s1 url=/api/v1/playback/hls/s1/master.m3u8?token=T episode=1")
	require.NotContains(t, joined, "BeginOpen", "the relayed stream another device plays is left alone")
	require.NotContains(t, joined, "PlayDebridStream")
	require.Contains(t, calls[0], "ShowOpening client=laptop")
}

// A browser that plays the file as it is goes through the relay, as PR 1's player did.
func TestBrowserStartPlaysDirectly(t *testing.T) {
	sessions := &fakeBrowserSessions{answer: BrowserChosen{Direct: true, Reason: "This device plays the file as it is"}}
	calls, states, _ := runBrowserStart(t, sessions, "laptop")
	require.Equal(t, []domain.StartState{domain.StartChoosingPath, domain.StartReady}, lastStates(states, 2))
	joined := strings.Join(calls, "\n")
	require.Contains(t, joined, "BeginOpen client=laptop")
	require.Contains(t, joined, "PlayDebridStream")
	require.NotContains(t, joined, "WatchHLS")
}

// While the relay serves another device, the choice may not pick the direct path.
func TestBrowserStartWhileTheRelayServesAnotherDevice(t *testing.T) {
	sessions := &fakeBrowserSessions{answer: BrowserChosen{SessionID: "s2", PlayURL: "/p"}}
	_, _, choice := runBrowserStart(t, sessions, "tv")
	require.False(t, choice.AllowDirect)
}

// A choice that fails closes the browser's player with its plain message and fails the start.
func TestBrowserStartFailure(t *testing.T) {
	sessions := &fakeBrowserSessions{err: errors.New("This server can't convert video right now, and this release's video (HEVC) can't play on this device. Pick another release.")}
	calls, states, _ := runBrowserStart(t, sessions, "")
	require.Equal(t, domain.StartFailed, states[len(states)-1])
	require.Contains(t, strings.Join(calls, "\n"), "AbortOpening client=laptop err=This server can't convert video right now")
}
