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
// device. Its player now closes, quietly: the device left on purpose, so no error and no failed
// stream state (the final review: a toast "Start it again" after pressing back). Only a start
// still waiting for its link, only when asked, and only that client.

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

func failedStates(ws *recordingWS) []recordedEvent {
	var out []recordedEvent
	for _, e := range ws.all() {
		if st, ok := e.payload.(StreamState); ok && e.kind == events.DebridStreamState && st.Status == StreamStatusFailed {
			out = append(out, e)
		}
	}
	return out
}

func stoppedStates(ws *recordingWS) []recordedEvent {
	var out []recordedEvent
	for _, e := range ws.all() {
		if st, ok := e.payload.(StreamState); ok && e.kind == events.DebridStreamState && st.Status == StreamStatusStopped {
			out = append(out, e)
		}
	}
	return out
}

func TestAStartStoppedByItsSessionClosesItsPlayerQuietly(t *testing.T) {
	s, player := startBrowserWaiting(t)
	require.True(t, s.repo.CancelDirectStreamOf("laptop", "vs-1", &CancelStreamOptions{NotifyStartStopped: true}))
	require.Empty(t, failedStates(s.ws), "no error: the device left on purpose")
	calls := strings.Join(player.all(), "\n")
	require.Contains(t, calls, "AbortOpening client=laptop err=<nil>", "its player closes, without a reason")
	stopped := stoppedStates(s.ws)
	require.Len(t, stopped, 1)
	require.Equal(t, "laptop", stopped[0].client)
}

// #376 final review (LOW): the TV's link start (no player on the server) gets the "stopped"
// state too, so it stops waiting; no error, and no player call.
func TestALinkStartStoppedByItsSessionGetsTheStoppedState(t *testing.T) {
	provider := newScriptedProvider()
	repo, ws, _ := newSessionTestRepo(t, provider)
	player := &fakePlayer{}
	repo.directStreamManager = player
	ctx := playback.WithViewerSession(profileCtx(5), "vs-tv", func() error { return nil })
	require.NoError(t, repo.StartStream(ctx, &StartStreamOptions{MediaId: 1, EpisodeNumber: 3, AniDBEpisode: "3",
		Torrent: charTorrent("aaa"), FileId: "7", ClientId: "tv-a", PlaybackType: PlaybackTypeExternalPlayer}))
	waitFor(t, "the link request", func() bool { return provider.isWaiting("item-aaa") })
	require.True(t, repo.CancelDirectStreamOf("tv-a", "vs-tv", &CancelStreamOptions{NotifyStartStopped: true}))
	stopped := stoppedStates(ws)
	require.Len(t, stopped, 1)
	require.Equal(t, "tv-a", stopped[0].client, "only that device")
	require.Empty(t, failedStates(ws))
	close(provider.gate("item-aaa"))
}

func TestAStartStoppedWithoutAskingSaysNothingNew(t *testing.T) {
	s, player := startBrowserWaiting(t)
	require.True(t, s.repo.CancelDirectStreamOf("laptop", "vs-1", &CancelStreamOptions{}))
	require.Empty(t, failedStates(s.ws))
	require.NotContains(t, strings.Join(player.all(), "\n"), "AbortOpening")
}

// A stream that already has its link (it plays) isn't "stopped before it started".
func TestAPlayingStreamStoppedBySessionIsNotToldAsAStart(t *testing.T) {
	s, player := startBrowserWaiting(t)
	close(s.provider.gate("item-br"))
	waitFor(t, "the link", func() bool { return s.repo.streamManager.streamURL("laptop") != "" })
	require.True(t, s.repo.CancelDirectStreamOf("laptop", "vs-1", &CancelStreamOptions{NotifyStartStopped: true}))
	require.NotContains(t, strings.Join(player.all(), "\n"), "AbortOpening client=laptop err=<nil>")
	require.Empty(t, stoppedStates(s.ws))
}
