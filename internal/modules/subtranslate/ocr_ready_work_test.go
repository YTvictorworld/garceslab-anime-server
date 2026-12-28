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

// Garceslab Anime (#376 with #385): the "an OCR track became ready" work of a device goes through
// the same per-device tracker as its "stream ready" work, so the device's newer stream cancels a
// translation-state request still running for the file it no longer plays. OCR runs for minutes,
// past the stream that asked for it: a track of a file the device no longer plays (another
// episode now, or it left the player) is dropped, so it neither cancels the current stream's work
// nor makes the device watch the old file again. Another device's stream cancels nothing.

type statusCall struct {
	req contracts.FileRequest
	ctx context.Context
}

type ocrReadyHarness struct {
	t       *testing.T
	bus     *eventbus.Bus
	m       *Module
	calls   chan statusCall
	stopped chan string
}

func newOCRReadyHarness(t *testing.T) *ocrReadyHarness {
	t.Helper()
	bus := eventbus.New(zerolog.Nop())
	t.Cleanup(bus.Close)
	h := &ocrReadyHarness{t: t, bus: bus, calls: make(chan statusCall, 16), stopped: make(chan string, 4)}
	h.m = &Module{d: Deps{Bus: bus}, log: zerolog.Nop()}
	h.m.streamStatus = func(ctx context.Context, req contracts.FileRequest) contracts.JobStatus {
		h.calls <- statusCall{req: req, ctx: ctx}
		<-ctx.Done() // a slow header read: ends only when cancelled (or at the module's stop)
		return contracts.JobStatus{}
	}
	h.m.stopWatching = func(clientID string) { h.stopped <- clientID }
	if err := h.m.listen(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.m.Stop(context.Background()) })
	return h
}

func (h *ocrReadyHarness) ready(ev playback.StreamEvent) {
	eventbus.Publish(h.bus, eventbus.NewTopic[playback.StreamEvent](playback.StreamReadyTopic), ev)
}

func (h *ocrReadyHarness) ocr(ev playback.StreamEvent, track int64) {
	eventbus.Publish(h.bus, eventbus.NewTopic[playback.OCRTrackReadyEvent](playback.OCRTrackReadyTopic), playback.OCRTrackReadyEvent{Stream: ev, Track: track})
}

func (h *ocrReadyHarness) stop(clientID string) {
	eventbus.Publish(h.bus, eventbus.NewTopic[playback.StreamStoppedEvent](playback.StreamStoppedTopic), playback.StreamStoppedEvent{ClientID: clientID})
	select {
	case got := <-h.stopped:
		if got != clientID {
			h.t.Fatalf("stopped watching %q, want %q", got, clientID)
		}
	case <-time.After(5 * time.Second):
		h.t.Fatal("the stream-stopped event was not handled")
	}
}

func (h *ocrReadyHarness) next(what string) statusCall {
	h.t.Helper()
	select {
	case c := <-h.calls:
		return c
	case <-time.After(5 * time.Second):
		h.t.Fatalf("no translation-state request for %s", what)
		return statusCall{}
	}
}

// noCallBefore checks that the next request is the probe's: the probe is an OCR event published
// right after the dropped one on the same subscription (handled in order), so a request for the
// dropped one would have come before it.
func (h *ocrReadyHarness) noCallBefore(marker statusCall, what string) {
	h.t.Helper()
	if marker.req.ClientID != "probe" {
		h.t.Fatalf("%s: a translation-state request came for %+v", what, marker.req)
	}
}

func cancelledSoon(t *testing.T, c statusCall, what string) {
	t.Helper()
	select {
	case <-c.ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatalf("%s goes on", what)
	}
}

func TestANewerStreamCancelsTheOCRReadyWork(t *testing.T) {
	h := newOCRReadyHarness(t)

	ep3 := playback.StreamEvent{ClientID: "web", ProfileID: 1, Provider: "p", InfoHash: "h3", FileID: "1", MediaID: 9, Episode: 3}
	h.ready(ep3)
	r3 := h.next("episode 3's stream")
	h.ocr(ep3, 4)
	ocr := h.next("episode 3's OCR track")
	if ocr.req.ClientID != "web" || ocr.req.Episode != 3 || ocr.req.InfoHash != "h3" || ocr.req.Position != -1 {
		t.Fatalf("unexpected request %+v", ocr.req)
	}
	cancelledSoon(t, r3, "episode 3's stream-ready work after its OCR track (the newest request wins)")

	// Another device's stream leaves it alone.
	tv := playback.StreamEvent{ClientID: "tv", ProfileID: 2, InfoHash: "h9", FileID: "1", MediaID: 9, Episode: 1}
	h.ready(tv)
	tvCall := h.next("the TV's stream")
	if ocr.ctx.Err() != nil {
		t.Fatal("another device's stream cancelled this device's OCR work")
	}

	// The same device starts episode 4: episode 3's OCR work is cancelled, episode 4's runs.
	ep4 := ep3
	ep4.InfoHash, ep4.Episode = "h4", 4
	h.ready(ep4)
	c4 := h.next("episode 4's stream")
	cancelledSoon(t, ocr, "episode 3's OCR work after episode 4 started")
	if c4.req.Episode != 4 || c4.ctx.Err() != nil {
		t.Fatalf("episode 4's work: %+v, err=%v", c4.req, c4.ctx.Err())
	}

	// An OCR track of the stream playing now replaces that device's earlier work, still without
	// touching the TV.
	h.ocr(ep4, 5)
	o4 := h.next("episode 4's OCR track")
	cancelledSoon(t, c4, "episode 4's stream-ready work after its OCR track")
	if o4.ctx.Err() != nil || tvCall.ctx.Err() != nil {
		t.Fatal("the newest work, or another device's, was cancelled")
	}

	// The module's stop ends everything still running.
	_ = h.m.Stop(context.Background())
	if o4.ctx.Err() == nil || tvCall.ctx.Err() == nil {
		t.Fatal("work goes on after the module stopped")
	}
}

// #376 review (MEDIUM): episode 3's OCR finishes after the device moved to episode 4. Its event
// must not cancel episode 4's running request nor ask anything for episode 3 (which would make
// the device watch episode 3's job again). The same after the device left the player.
func TestALateOCRTrackOfAnotherFileIsDropped(t *testing.T) {
	h := newOCRReadyHarness(t)
	probe := playback.StreamEvent{ClientID: "probe", InfoHash: "hp", FileID: "1"}
	h.ready(probe)
	h.next("the probe's stream")

	ep3 := playback.StreamEvent{ClientID: "web", ProfileID: 1, Provider: "p", InfoHash: "h3", FileID: "1", MediaID: 9, Episode: 3}
	ep4 := ep3
	ep4.InfoHash, ep4.Episode = "h4", 4
	h.ready(ep3)
	r3 := h.next("episode 3's stream")
	h.ready(ep4)
	c4 := h.next("episode 4's stream")
	cancelledSoon(t, r3, "episode 3's work after episode 4 started")

	// Episode 3's OCR track arrives late.
	h.ocr(ep3, 4)
	h.ocr(probe, 1) // handled after the late event, in order
	h.noCallBefore(h.next("the probe"), "a late OCR track of episode 3")
	if c4.ctx.Err() != nil {
		t.Fatal("a late OCR track of episode 3 cancelled episode 4's work")
	}

	// The same file in another release slot (same hash, another file) is another file too.
	other := ep4
	other.FileID = "2"
	h.ocr(other, 4)
	h.ocr(probe, 1)
	h.noCallBefore(h.next("the probe"), "an OCR track of another file of the same release")

	// The device leaves the player: episode 4's OCR track coming afterwards is dropped as well.
	h.stop("web")
	cancelledSoon(t, c4, "episode 4's work after the device left the player")
	h.ocr(ep4, 5)
	h.ocr(probe, 1)
	h.noCallBefore(h.next("the probe"), "an OCR track after the device left the player")

	// A request without a device still goes through (no device to point at the old file).
	h.ocr(playback.StreamEvent{InfoHash: "h5", FileID: "1", Episode: 5}, 1)
	if c := h.next("an OCR track without a device"); c.req.InfoHash != "h5" {
		t.Fatalf("unexpected request %+v", c.req)
	}
}
