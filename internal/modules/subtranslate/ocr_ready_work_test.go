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
// translation-state request still running for the file it no longer plays (it could otherwise
// make the device watch that file again). Another device's stream cancels nothing of it.
func TestANewerStreamCancelsTheOCRReadyWork(t *testing.T) {
	bus := eventbus.New(zerolog.Nop())
	defer bus.Close()

	type call struct {
		req contracts.FileRequest
		ctx context.Context
	}
	calls := make(chan call, 8)
	m := &Module{d: Deps{Bus: bus}, log: zerolog.Nop()}
	m.streamStatus = func(ctx context.Context, req contracts.FileRequest) {
		calls <- call{req: req, ctx: ctx}
		<-ctx.Done() // a slow header read: ends only when cancelled (or at the module's stop)
	}
	if err := m.listen(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Stop(context.Background()) }()

	next := func(what string) call {
		t.Helper()
		select {
		case c := <-calls:
			return c
		case <-time.After(5 * time.Second):
			t.Fatalf("no translation-state request for %s", what)
			return call{}
		}
	}
	cancelledSoon := func(c call, what string) {
		t.Helper()
		select {
		case <-c.ctx.Done():
		case <-time.After(5 * time.Second):
			t.Fatalf("%s goes on", what)
		}
	}

	ep3 := playback.StreamEvent{ClientID: "web", ProfileID: 1, Provider: "p", InfoHash: "h3", FileID: "1", MediaID: 9, Episode: 3}
	eventbus.Publish(bus, eventbus.NewTopic[playback.OCRTrackReadyEvent](playback.OCRTrackReadyTopic), playback.OCRTrackReadyEvent{Stream: ep3, Track: 4})
	ocr := next("episode 3's OCR track")
	if ocr.req.ClientID != "web" || ocr.req.Episode != 3 || ocr.req.InfoHash != "h3" || ocr.req.Position != -1 {
		t.Fatalf("unexpected request %+v", ocr.req)
	}

	// Another device's stream leaves it alone.
	tv := playback.StreamEvent{ClientID: "tv", ProfileID: 2, InfoHash: "h9", FileID: "1", MediaID: 9, Episode: 1}
	eventbus.Publish(bus, eventbus.NewTopic[playback.StreamEvent](playback.StreamReadyTopic), tv)
	tvCall := next("the TV's stream")
	time.Sleep(20 * time.Millisecond)
	if ocr.ctx.Err() != nil {
		t.Fatal("another device's stream cancelled this device's OCR work")
	}

	// The same device starts episode 4: episode 3's OCR work is cancelled, episode 4's runs.
	ep4 := ep3
	ep4.InfoHash, ep4.Episode = "h4", 4
	eventbus.Publish(bus, eventbus.NewTopic[playback.StreamEvent](playback.StreamReadyTopic), ep4)
	c4 := next("episode 4's stream")
	cancelledSoon(ocr, "episode 3's OCR work after episode 4 started")
	if c4.req.Episode != 4 || c4.ctx.Err() != nil {
		t.Fatalf("episode 4's work: %+v, err=%v", c4.req, c4.ctx.Err())
	}

	// An OCR track of the stream playing now replaces that device's earlier work too (the newest
	// request for the device wins), still without touching the TV.
	ep4OCR := playback.OCRTrackReadyEvent{Stream: ep4, Track: 5}
	eventbus.Publish(bus, eventbus.NewTopic[playback.OCRTrackReadyEvent](playback.OCRTrackReadyTopic), ep4OCR)
	o4 := next("episode 4's OCR track")
	cancelledSoon(c4, "episode 4's stream-ready work after its OCR track")
	if o4.ctx.Err() != nil || tvCall.ctx.Err() != nil {
		t.Fatal("the newest work, or another device's, was cancelled")
	}

	// The module's stop ends everything still running.
	_ = m.Stop(context.Background())
	if o4.ctx.Err() == nil || tvCall.ctx.Err() == nil {
		t.Fatal("work goes on after the module stopped")
	}
}
