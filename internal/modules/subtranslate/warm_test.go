package subtranslate

import (
	"context"
	"testing"
	"time"

	"github.com/rs/zerolog"

	playback "seanime/internal/modules/playback/contracts"
	contracts "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/shared/eventbus"
)

// #376 review (owner, GPU memory): the language model (2.9 of the GPU's 4 GB for 5 minutes) was
// loaded on every stream start of a profile with automatic translation, also when the file was
// already translated or had Spanish, and that memory was missing for the video converter. It is
// loaded only when the file's state says a job is about to need it.
func TestTheModelIsWarmedOnlyWhenATranslationIsAboutToRun(t *testing.T) {
	bus := eventbus.New(zerolog.Nop())
	t.Cleanup(bus.Close)
	states := map[string]contracts.State{
		"done": contracts.StateReady, "spanish": contracts.StateHasSpanish, "running": contracts.StateTranslating,
		"off": contracts.StateNone, "queued": contracts.StateQueued, "reading": contracts.StateExtracting,
		"toomany": contracts.StateQueued,
	}
	answered := make(chan string, 16)
	warmed := make(chan int64, 16)
	m := &Module{d: Deps{Bus: bus}, log: zerolog.Nop()}
	m.streamStatus = func(_ context.Context, req contracts.FileRequest) contracts.JobStatus {
		defer func() { answered <- req.InfoHash }()
		st := contracts.JobStatus{State: states[req.InfoHash], JobID: "job-" + req.InfoHash}
		if req.InfoHash == "toomany" {
			st.JobID = "" // queued without a job: too many live jobs, nothing runs
		}
		return st
	}
	m.warm = func(_ context.Context, profileID int64) { warmed <- profileID }
	m.stopWatching = func(string) {}
	if err := m.listen(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop(context.Background()) })

	// A stream start's "resolving" warms nothing any more.
	eventbus.Publish(bus, eventbus.NewTopic[playback.StreamEvent](playback.StreamResolvingTopic), playback.StreamEvent{ClientID: "tv", ProfileID: 1})

	for i, file := range []string{"done", "spanish", "running", "off", "toomany", "queued", "reading"} {
		profile := int64(i + 1)
		eventbus.Publish(bus, eventbus.NewTopic[playback.StreamEvent](playback.StreamReadyTopic),
			playback.StreamEvent{ClientID: file, ProfileID: profile, InfoHash: file, FileID: "1", MediaID: 9, Episode: 1})
		select {
		case <-answered:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: no state asked", file)
		}
		want := file == "queued" || file == "reading"
		select {
		case got := <-warmed:
			if !want || got != profile {
				t.Fatalf("%s: the model was loaded (profile %d)", file, got)
			}
		case <-time.After(100 * time.Millisecond):
			if want {
				t.Fatalf("%s: the model wasn't loaded for a job about to run", file)
			}
		}
	}
	select {
	case got := <-warmed:
		t.Fatalf("an extra load (profile %d)", got)
	default:
	}
}
