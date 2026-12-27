package cassette

import (
	"fmt"

	"seanime/internal/util"
)

// Pacing a playback session's ffmpeg (#100, found on the test server): a head used to convert its
// whole range (100 segments, 3 to 7 minutes of video) as fast as it could. NVENC converts 6 to
// 9.5 times faster than the episode plays, so a head ran flat out for most of a minute, and a
// Hi10p source (decoded on the CPU) took about 3 cores and drove the mini PC's CPU from 66 to
// 91 °C within seconds; it also read the debrid file far ahead of the viewer (a 1.4 GB episode in
// about 5 minutes). Playing needs about a ninth of that work.
//
// So a remote source's head (the playback sessions': converted, repackaged and its audio) reads
// its input at pacedReadRate times the speed it plays, after a first pacedInitialBurst seconds
// read at once (the start, a seek or a quality switch gets its first segments without waiting),
// and covers at most pacedHeadSeconds of video. A head then stays at most about three minutes
// ahead of where it started, and the next head starts when the player's requests come near the
// end of its range (prefetch), with a burst of its own. ffmpeg's own -readrate keeps every rule
// of the heads as they were: a seek or a switch is a new head, with its own burst; nothing is
// paused or resumed from outside. The local files' transcoder (Seanime's) isn't paced.
const (
	// pacedReadRate is 1.5: a margin over playing speed for the network and the decoder, while
	// a Hi10p conversion takes about half a core instead of three.
	pacedReadRate = 1.5
	// pacedInitialBurst is 30 s of video read at once: the first segments come at full speed.
	pacedInitialBurst = 30
	// pacedHeadSeconds bounds how far one head converts: about three minutes of video.
	pacedHeadSeconds = 180
)

// pacedSpawnDistance is how far ahead of a running paced head (seconds of video) a request may
// be and still wait for it: 12 s take it 8 s at pacedReadRate. Further (a skipped opening, a
// switch back to a tier whose head is behind), a new head with its own burst serves it at once;
// the old head stops when it reaches a segment the new one made. The player's requests in order
// are one segment after the head, so they keep waiting for it.
const pacedSpawnDistance = 12

// pacedTooFar reports whether a request for seg, distance seconds ahead of the nearest head behind
// it (at segment head), gets a new head instead of waiting (a remote source's paced heads only).
// The next segment after the head always waits, however long it is: a remux of a file with
// keyframes 15-20 s apart has segments that long (review of #376).
func (p *Pipeline) pacedTooFar(seg, head int32, distance float64) bool {
	return p.session.Remote && distance > pacedSpawnDistance && seg > head+1
}

// pacedInputArgs are the input options that pace a remote source's ffmpeg.
func pacedInputArgs(remote bool) []string {
	if !remote {
		return nil
	}
	return []string{"-readrate", fmt.Sprint(pacedReadRate), "-readrate_initial_burst", fmt.Sprint(pacedInitialBurst)}
}

// pacedEnd shortens a remote source's head [start, end) to at most pacedHeadSeconds of video (at
// least one segment).
func (p *Pipeline) pacedEnd(start, end int32) int32 {
	if !p.session.Remote || end <= start+1 {
		return end
	}
	from := p.session.Keyframes.Get(start)
	for i := start + 1; i < end; i++ {
		if p.session.Keyframes.Get(i)-from >= pacedHeadSeconds {
			return i
		}
	}
	return end
}

// pacedPrefetchSeconds is how near the player's requests the first segment not made yet must be
// for its head to start (seconds of video).
const pacedPrefetchSeconds = 40

// pacedPrefetchLocked is a paced session's prefetch (headsMu held for reading): it looks at the
// first segment after the player's request that isn't made yet, and when that one is within
// pacedPrefetchSeconds and no head covers it, starts its head, whether the head before it is
// still running or not (a paced head ends about 100 s after it started, its 180 s made). At most
// one head ahead: a segment a head covers waits for it. Seanime's rule (a look-ahead growing with
// the request rate, up to 30 segments) started the head after next whenever a head finished, and
// with hls.js buffering minutes ahead the converter ran 5 to 9 minutes ahead of the viewer; the
// first version of this rule only started the next head while the current one was alive, so the
// next one mostly started on demand, with the player waiting (reviews of #376).
func (p *Pipeline) pacedPrefetchLocked(current, length int32) {
	from := p.session.Keyframes.Get(current)
	next := int32(-1)
	for i := current + 1; i < length; i++ {
		if p.session.Keyframes.Get(i)-from > pacedPrefetchSeconds {
			return // everything near enough is made
		}
		if !p.segments.IsReady(i) {
			next = i
			break
		}
	}
	if next < 0 || p.isScheduled(next) {
		return // nothing to make, or a head is making it
	}
	if !p.pacedPrefetching.CompareAndSwap(false, true) {
		return // another request's prefetch is starting it
	}
	go func(s int32) {
		defer p.pacedPrefetching.Store(false)
		defer util.RecoverInModule(panicModule)
		_ = p.runHead(p.ctx, s)
	}(next)
}
