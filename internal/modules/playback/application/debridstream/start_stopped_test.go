package debridstream

import (
	"context"
	"strings"
	"testing"

	"seanime/internal/events"
	debrid "seanime/internal/modules/debrid/contracts"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"

	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// #376 review (TV simulator): a start whose viewer session ended by the device's own "stopped"
// (which sends the device no viewer-session-ended event) was cancelled with no word to the
// device. Its client now hears it: a failed stream state with STREAM_START_SESSION_ENDED, and its
// player closed with the reason. Only a start still waiting for its link, only when asked, and
// only to that client.

// startBrowserWaiting starts a "browser" start of client "laptop" for viewer session "vs-1" and
// leaves it waiting for its link.
func startBrowserWaiting(t *testing.T) (*flowScenario, *browserPlayer) {
	t.Helper()
	var out strings.Builder
	s := newFlowScenario(t, &out, "browser", nil)
	s.repo.provider = mo.Some[debrid.Provider](s.flow)
	player := &browserPlayer{fakePlayer: &fakePlayer{open: true}}
	s.player = player.fakePlayer
	s.repo.directStreamManager = player
	s.repo.browserSessions = &fakeBrowserSessions{answer: BrowserChosen{SessionID: "s1", PlayURL: "/p"}}
	profile := domain.ClientProfile{Preset: domain.PresetBrowser, HLS: domain.HLSMSE}
	ctx := playback.WithViewerSession(context.Background(), "vs-1", func() error { return nil })
	s.startCtx(ctx, &StartStreamOptions{MediaId: 1, EpisodeNumber: 1, AniDBEpisode: "1", Torrent: charTorrent("br"), FileId: "1",
		ClientId: "laptop", PlaybackType: PlaybackTypeBrowser, ClientProfile: &profile})
	s.settle("item-br")
	return s, player
}

func stoppedStates(ws *recordingWS) []recordedEvent {
	var out []recordedEvent
	for _, e := range ws.all() {
		if st, ok := e.payload.(StreamState); ok && e.kind == events.DebridStreamState && st.ErrorCode == startStoppedCode {
			out = append(out, e)
		}
	}
	return out
}

func TestAStartStoppedByItsSessionTellsItsClient(t *testing.T) {
	s, player := startBrowserWaiting(t)
	require.True(t, s.repo.CancelDirectStreamOf("laptop", "vs-1", &CancelStreamOptions{NotifyStartStopped: true}))

	evs := stoppedStates(s.ws)
	require.Len(t, evs, 1)
	require.Equal(t, "laptop", evs[0].client, "only the starting client")
	st := evs[0].payload.(StreamState)
	require.Equal(t, StreamStatusFailed, st.Status)
	require.Contains(t, st.Message, "Start it again")
	require.Contains(t, strings.Join(player.all(), "\n"), "AbortOpening client=laptop err=The stream was stopped before it started")
}

func TestAStartStoppedWithoutAskingSaysNothingNew(t *testing.T) {
	s, player := startBrowserWaiting(t)
	require.True(t, s.repo.CancelDirectStreamOf("laptop", "vs-1", &CancelStreamOptions{}))
	require.Empty(t, stoppedStates(s.ws))
	require.NotContains(t, strings.Join(player.all(), "\n"), "AbortOpening")
}

// A stream that already has its link (it plays) isn't "stopped before it started".
func TestAPlayingStreamStoppedBySessionIsNotToldAsAStart(t *testing.T) {
	s, _ := startBrowserWaiting(t)
	close(s.provider.gate("item-br"))
	waitFor(t, "the link", func() bool { return s.repo.streamManager.streamURL("laptop") != "" })
	require.True(t, s.repo.CancelDirectStreamOf("laptop", "vs-1", &CancelStreamOptions{NotifyStartStopped: true}))
	require.Empty(t, stoppedStates(s.ws))
}
