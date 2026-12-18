package nativeplayer

// Characterization test of the native player's events (refactor step S-15, PR 3b of the grouped
// refactor): every server event the native player sends ("nativeplayer" websocket events), who
// receives it (one client or everyone), its JSON payload, and what the video core hears. It locks
// them before the native player moves into the playback module. Regenerate the golden file only
// on purpose:
//
//	go test ./internal/nativeplayer -run Characterization -update-golden

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/events"
	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

type recordingWS struct {
	*events.MockWSEventManager
	mu  sync.Mutex
	out *strings.Builder
}

func (w *recordingWS) record(to, kind string, payload any, noLog []bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, _ := json.Marshal(payload)
	fmt.Fprintf(w.out, "sent to=%s %s noLog=%v %s\n", to, kind, noLog, b)
}

func (w *recordingWS) SendEvent(t string, payload interface{}) { w.record("*", t, payload, nil) }
func (w *recordingWS) SendEventTo(clientId string, t string, payload interface{}, noLog ...bool) {
	w.record(clientId, t, payload, noLog)
}

type recordingVideoCore struct{ out *strings.Builder }

func (v *recordingVideoCore) RecordEvent(event *mkvparser.SubtitleEvent) {
	fmt.Fprintf(v.out, "videocore RecordEvent %q\n", event.Text)
}
func (v *recordingVideoCore) Reset()     { v.out.WriteString("videocore Reset\n") }
func (v *recordingVideoCore) Terminate() { v.out.WriteString("videocore Terminate\n") }

func TestCharacterizationNativePlayerEvents(t *testing.T) {
	var out strings.Builder
	logger := zerolog.Nop()
	ws := &recordingWS{MockWSEventManager: events.NewMockWSEventManager(&logger), out: &out}
	np := New(NewNativePlayerOptions{WsEventManager: ws, Logger: &logger, VideoCore: &recordingVideoCore{out: &out}})

	sub := func(text string) *mkvparser.SubtitleEvent {
		return &mkvparser.SubtitleEvent{TrackNumber: 3, Text: text, StartTime: 1.5, Duration: 2, CodecID: "S_TEXT/ASS"}
	}
	step := func(name string, f func()) {
		out.WriteString("# " + name + "\n")
		f()
	}
	step("open and await", func() { np.OpenAndAwait("tv", "Resolving the stream") })
	step("open and await without client", func() { np.OpenAndAwait("", "Resolving the stream") })
	step("abort open", func() { np.AbortOpen("tv", "cancelled") })
	step("watch", func() {
		np.Watch("tv", &PlaybackInfo{ID: "pb-1", StreamType: StreamTypeDebrid, StreamUrl: "/api/v1/directstream/stream?id=pb-1", MimeType: "video/x-matroska", ContentLength: 1024})
	})
	step("one subtitle event", func() { np.SubtitleEvent("tv", sub("Hello")) })
	step("subtitle events", func() { np.SubtitleEvents("tv", []*mkvparser.SubtitleEvent{sub("One"), sub("Two")}) })
	step("subtitle events with a generation", func() {
		np.SubtitleEventsWithGen("tv", []*mkvparser.SubtitleEvent{sub("After seek")}, "pb-1", 7, 120.5)
	})
	step("set tracks", func() {
		np.SetTracks("tv", []*mkvparser.TrackInfo{{Number: 3, Type: mkvparser.TrackTypeSubtitle, CodecID: "S_TEXT/ASS", Name: "English", Language: "eng", Default: true}})
	})
	step("error", func() { np.Error("tv", errors.New("the link expired")) })
	step("stop", func() { np.Stop() })

	path := filepath.Join("testdata", "nativeplayer_characterization.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, []byte(out.String()), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), out.String(), "the native player's events changed (golden file %s)", path)
}
