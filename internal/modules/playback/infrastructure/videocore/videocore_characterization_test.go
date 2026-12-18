package videocore

// Characterization test of the video core's event sequence (refactor step S-15, PR 3 of the
// grouped refactor). The TV and the web player drive one playback through the "videocore"
// websocket events; this test locks, for a whole playback, which video events the server's
// modules hear (directstream, continuity, the playlist and plugins subscribe to them) and which
// commands the server sends back to the player, before playback moves into its own module. The
// expected sequence is a golden file in testdata/; regenerate it only on purpose:
//
//	go test ./internal/videocore -run Characterization -update-golden

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/util"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

// markerEvent is pushed after each step: the dispatcher is sequential, so once the marker reaches
// the subscriber every event of the step has too.
const markerError = "characterization-marker"

func TestCharacterizationVideoCoreEventSequence(t *testing.T) {
	logger := util.NewLogger()
	ws := newRecordingWSEventManager()
	ws.setClientIds("player-client")
	vc := New(NewVideoCoreOptions{WsEventManager: ws, Logger: logger})
	t.Cleanup(vc.Shutdown)

	sub := vc.Subscribe("characterization")
	t.Cleanup(func() { vc.Unsubscribe("characterization") })

	var out strings.Builder
	record := func(step string, evs []VideoEvent) {
		out.WriteString("# " + step + "\n")
		for _, e := range evs {
			b, err := json.Marshal(e)
			require.NoError(t, err)
			fmt.Fprintf(&out, "event %T %s\n", e, b)
		}
		for _, s := range ws.sentEvents() {
			b, err := json.Marshal(s.payload)
			require.NoError(t, err)
			fmt.Fprintf(&out, "sent to=%s %s %s\n", s.clientId, s.eventType, b)
		}
		ws.resetSent()
	}

	// flush waits until the listener has handled every client event sent so far: the
	// subscription channel holds one event, so the second no-op send returns only after the
	// listener took the first one, which comes after the real event.
	flush := func() {
		for i := 0; i < 2; i++ {
			ws.MockSendVideoCoreEvent(ClientEvent{ClientId: "player-client", Type: "characterization-noop"})
		}
	}

	// collect reads the subscriber until the marker (or, without a playback, until wantLast).
	collect := func(withMarker bool, wantLast func(VideoEvent) bool) []VideoEvent {
		if withMarker {
			vc.PushEvent(&VideoErrorEvent{Error: markerError})
		}
		var evs []VideoEvent
		deadline := time.After(10 * time.Second)
		for {
			select {
			case e := <-sub.Events():
				if ee, ok := e.(*VideoErrorEvent); ok && ee.Error == markerError {
					return evs
				}
				evs = append(evs, e)
				if !withMarker && wantLast(e) {
					return evs
				}
			case <-deadline:
				t.Fatalf("timed out; events so far: %v", evs)
			}
		}
	}

	clientStep := func(name string, typ ClientEventType, payload any) {
		ev := ClientEvent{ClientId: "player-client", Type: typ}
		if payload != nil {
			ev.Payload = mustMarshalRaw(t, payload)
		}
		ws.MockSendVideoCoreEvent(ev)
		flush()
		record(name, collect(true, nil))
	}
	serverStep := func(name string, do func()) {
		do()
		record(name, collect(true, nil))
	}

	state := newPlaybackState("playback-1")
	state.PlayerType = NativePlayer
	state.PlaybackInfo.PlaybackType = PlaybackTypeDebrid

	clientStep("video-loaded", PlayerEventVideoLoaded, clientVideoLoadedPayload{State: *state})
	clientStep("video-loaded-metadata", PlayerEventVideoLoadedMetadata, clientVideoStatusPayload{CurrentTime: 0, Duration: 1420})
	clientStep("video-can-play", PlayerEventVideoCanPlay, clientVideoStatusPayload{CurrentTime: 0, Duration: 1420})
	clientStep("video-status", PlayerEventVideoStatus, clientVideoStatusPayload{CurrentTime: 12, Duration: 1420})
	clientStep("video-subtitle-track", PlayerEventVideoSubtitleTrack, clientVideoSubtitleTrackPayload{TrackNumber: 3, Kind: "event"})
	clientStep("video-audio-track", PlayerEventVideoAudioTrack, clientVideoAudioTrackPayload{TrackNumber: 2})
	clientStep("video-paused", PlayerEventVideoPaused, clientVideoStatusPayload{CurrentTime: 300, Duration: 1420})
	clientStep("video-resumed", PlayerEventVideoResumed, clientVideoStatusPayload{CurrentTime: 300, Duration: 1420})
	clientStep("video-seeked", PlayerEventVideoSeeked, clientVideoStatusPayload{CurrentTime: 900, Duration: 1420})
	clientStep("video-fullscreen", PlayerEventVideoFullscreen, clientVideoFullscreenPayload{Fullscreen: true})
	clientStep("video-error", PlayerEventVideoError, clientVideoErrorPayload{Error: "decode error"})

	// Commands the server sends to the player of the current playback.
	serverStep("server pause", vc.Pause)
	serverStep("server resume", vc.Resume)
	serverStep("server seek", func() { vc.Seek(10) })
	serverStep("server seek-to", func() { vc.SeekTo(600) })
	serverStep("server subtitle track", func() { vc.SetSubtitleTrack(4) })
	serverStep("server audio track", func() { vc.SetAudioTrack(1) })
	serverStep("server message", func() { vc.ShowMessage("hello", 2000) })

	clientStep("video-completed", PlayerEventVideoCompleted, clientVideoStatusPayload{CurrentTime: 1300, Duration: 1420})
	clientStep("video-ended", PlayerEventVideoEnded, clientVideoEndedPayload{AutoNext: true})

	// A client that isn't the owner can't drive the playback while the owner is connected.
	ws.MockSendVideoCoreEvent(ClientEvent{ClientId: "other-client", Type: PlayerEventVideoPaused, Payload: mustMarshalRaw(t, clientVideoStatusPayload{CurrentTime: 1, Duration: 1420})})
	flush()
	record("video-paused from another client", collect(true, nil))

	// Terminating clears the playback: there is no marker afterwards.
	ws.MockSendVideoCoreEvent(ClientEvent{ClientId: "player-client", Type: PlayerEventVideoTerminated})
	flush()
	record("video-terminated", collect(false, func(e VideoEvent) bool { _, ok := e.(*VideoTerminatedEvent); return ok }))
	_, hasState := vc.GetPlaybackState()
	fmt.Fprintf(&out, "# after terminate: playback state kept=%v\n", hasState)
	serverStep2 := func(name string, do func()) {
		do()
		record(name, nil)
	}
	serverStep2("server pause without a playback", vc.Pause)

	checkGolden(t, "videocore_event_sequence.golden", out.String())
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, []byte(got), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), got, "the event sequence changed (golden file %s)", path)
}
