package ocrtracks

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"seanime/internal/modules/playback/domain"
	"seanime/internal/shared/thermal"

	"github.com/stretchr/testify/require"
)

type memStore struct {
	mu    sync.Mutex
	recs  map[string]Record
	srt   map[string][]byte
	sets  int
	saves int
}

func newMemStore() *memStore { return &memStore{recs: map[string]Record{}, srt: map[string][]byte{}} }

func (m *memStore) Get(f domain.OCRFile, track int64) (Record, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.recs[jobKey(f, track)]
	return r, ok
}
func (m *memStore) List(f domain.OCRFile) []Record {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Record
	for _, r := range m.recs {
		if r.File.Key() == f.Key() {
			out = append(out, r)
		}
	}
	return out
}
func (m *memStore) Save(r Record, srt []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.saves++
	m.recs[jobKey(r.File, r.Track)] = r
	m.srt[jobKey(r.File, r.Track)] = srt
	return nil
}
func (m *memStore) SetState(r Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sets++
	m.recs[jobKey(r.File, r.Track)] = r
	return nil
}
func (m *memStore) ReadSRT(f domain.OCRFile, track int64) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.srt[jobKey(f, track)]
	if !ok {
		return nil, ErrNoText
	}
	return b, nil
}
func (m *memStore) Touch(domain.OCRFile, int64) {}

// fakeRecognizer makes n cues, calling wait before each, optionally failing or blocking.
type fakeRecognizer struct {
	mu    sync.Mutex
	runs  int
	n     int
	fail  error
	gate  chan struct{}
	waits int
}

func (f *fakeRecognizer) Run(ctx context.Context, job Job, wait func(context.Context) error, progress func([]domain.OCRCue, Stats)) error {
	f.mu.Lock()
	f.runs++
	gate := f.gate
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var cues []domain.OCRCue
	for i := 0; i < f.n; i++ {
		if err := wait(ctx); err != nil {
			return err
		}
		f.mu.Lock()
		f.waits++
		f.mu.Unlock()
		cues = append(cues, domain.OCRCue{Start: time.Duration(f.n-i) * time.Second, End: time.Duration(f.n-i)*time.Second + time.Second, Text: "line"})
		progress(cues, Stats{Kept: len(cues), Skipped: 1})
	}
	return f.fail
}

func (f *fakeRecognizer) count() int { f.mu.Lock(); defer f.mu.Unlock(); return f.runs }

var file = domain.OCRFile{Provider: "torbox", InfoHash: "abc", FileID: "3"}

func newTestService(t *testing.T, rec Recognizer, opts ...func(*Options)) (*Service, *memStore, func() []domain.OCRState) {
	t.Helper()
	store := newMemStore()
	var mu sync.Mutex
	var states []domain.OCRState
	o := Options{Store: store, Recognizer: rec, Changed: func(_ domain.OCRFile, _ int64, st domain.OCRState) {
		mu.Lock()
		states = append(states, st)
		mu.Unlock()
	}}
	for _, f := range opts {
		f(&o)
	}
	s := New(o)
	s.Start()
	t.Cleanup(s.Close)
	return s, store, func() []domain.OCRState {
		mu.Lock()
		defer mu.Unlock()
		return append([]domain.OCRState(nil), states...)
	}
}

func waitState(t *testing.T, store *memStore, want domain.OCRState) Record {
	t.Helper()
	var rec Record
	require.Eventually(t, func() bool {
		r, ok := store.Get(file, 4)
		rec = r
		return ok && r.State == want
	}, 5*time.Second, time.Millisecond)
	return rec
}

// A track is recognised once per file: asking again while it works, or once it is ready, runs
// nothing more (plan §5.1 "once per file").
func TestOCROncePerFile(t *testing.T) {
	rec := &fakeRecognizer{n: 3, gate: make(chan struct{})}
	s, store, states := newTestService(t, rec)
	st, err := s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.NoError(t, err)
	require.Equal(t, domain.OCRWorking, st)
	st, err = s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.NoError(t, err)
	require.Equal(t, domain.OCRWorking, st, "already queued")
	close(rec.gate)
	r := waitState(t, store, domain.OCRReady)
	require.Equal(t, Stats{Kept: 3, Skipped: 1}, r.Stats)
	st, err = s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.NoError(t, err)
	require.Equal(t, domain.OCRReady, st)
	require.Equal(t, 1, rec.count(), "recognised once")
	srt, state, err := s.SRT(file, 4)
	require.NoError(t, err)
	require.Equal(t, domain.OCRReady, state)
	require.Contains(t, string(srt), "1\n00:00:01,000 --> 00:00:02,000\nline", "the cues sorted by time")
	require.Eventually(t, func() bool { return len(states()) == 2 }, time.Second, time.Millisecond)
	require.Equal(t, []domain.OCRState{domain.OCRWorking, domain.OCRReady}, states())
	require.Len(t, s.Tracks(file), 1)
}

// A failed track keeps what it recognised, says so, and is tried again once its wait is over
// (review LOW 2: 1 h, then 6 h, then 24 h; given up after MaxFailures failures in a row).
func TestOCRFailureIsRetried(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	rec := &fakeRecognizer{n: 2, fail: errors.New("the link expired")}
	s, store, _ := newTestService(t, rec, func(o *Options) { o.Now = clock })
	job := Job{File: file, Track: 4, Lang: "eng"}
	_, err := s.Enqueue(job, "")
	require.NoError(t, err)
	r := waitState(t, store, domain.OCRFailed)
	require.Equal(t, "the link expired", r.Error)
	require.Equal(t, 2, r.Stats.Kept)
	require.Equal(t, 1, r.Failures)
	require.True(t, s.Settled(file), "a start doesn't read the file again while it waits")

	st, err := s.Enqueue(job, "")
	require.ErrorIs(t, err, ErrRetryLater, "not before the hour")
	require.Equal(t, domain.OCRFailed, st)
	require.Equal(t, 1, rec.count())

	for i, wait := range []time.Duration{time.Hour, 6 * time.Hour, 24 * time.Hour} {
		advance(wait - time.Minute)
		_, err = s.Enqueue(job, "")
		require.ErrorIs(t, err, ErrRetryLater, "failure %d: still waiting", i+1)
		advance(time.Minute)
		_, err = s.Enqueue(job, "")
		require.NoError(t, err, "failure %d: tried again after %s", i+1, wait)
		require.Eventually(t, func() bool { r, _ := store.Get(file, 4); return r.Failures == i+2 }, 5*time.Second, time.Millisecond)
	}
	advance(1000 * time.Hour)
	_, err = s.Enqueue(job, "")
	require.ErrorIs(t, err, ErrRetryLater, "given up after %d failures", MaxFailures)
	require.Equal(t, MaxFailures, rec.count())

	// A track that works resets its count.
	other := Job{File: file, Track: 5, Lang: "eng"}
	_, err = s.Enqueue(other, "")
	require.NoError(t, err)
	require.Eventually(t, func() bool { r, _ := store.Get(file, 5); return r.State == domain.OCRFailed }, 5*time.Second, time.Millisecond)
	rec.mu.Lock()
	rec.fail = nil
	rec.mu.Unlock()
	advance(time.Hour)
	_, err = s.Enqueue(other, "")
	require.NoError(t, err)
	require.Eventually(t, func() bool { r, _ := store.Get(file, 5); return r.State == domain.OCRReady && r.Failures == 0 }, 5*time.Second, time.Millisecond)
}

// One OCR at a time per session; 5 requests a minute per client (plan §8.4).
func TestOCRLimits(t *testing.T) {
	now := time.Unix(0, 0)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	rec := &fakeRecognizer{n: 1, gate: make(chan struct{})}
	s, store, _ := newTestService(t, rec, func(o *Options) { o.Now = clock })
	_, err := s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "session-1")
	require.NoError(t, err)
	_, err = s.Enqueue(Job{File: file, Track: 5, Lang: "eng"}, "session-1")
	require.ErrorIs(t, err, ErrBusy, "one running OCR per session")
	_, err = s.Enqueue(Job{File: file, Track: 5, Lang: "eng"}, "session-2")
	require.NoError(t, err, "another session may")
	close(rec.gate)
	waitState(t, store, domain.OCRReady)
	require.Eventually(t, func() bool {
		_, err := s.Enqueue(Job{File: file, Track: 6, Lang: "eng"}, "session-1")
		return err == nil
	},
		5*time.Second, time.Millisecond, "free again once its OCR ended")

	for range RequestsPerMinute {
		require.True(t, s.Allow("laptop"))
	}
	require.False(t, s.Allow("laptop"), "the sixth in a minute")
	require.True(t, s.Allow("tv"), "per client")
	mu.Lock()
	now = now.Add(time.Minute)
	mu.Unlock()
	require.True(t, s.Allow("laptop"), "a minute later")

	_, err = s.Enqueue(Job{File: file, Track: 4, Lang: "jpn"}, "")
	require.Error(t, err, "no OCR language data for Japanese")
	_, err = s.Enqueue(Job{File: domain.OCRFile{}, Track: 4, Lang: "eng"}, "")
	require.Error(t, err, "no file")
}

type fakeThermo struct {
	mu  sync.Mutex
	cpu float64
	seq uint64
}

func (f *fakeThermo) set(c float64) { f.mu.Lock(); f.cpu = c; f.seq++; f.mu.Unlock() }
func (f *fakeThermo) Read() (thermal.Reading, thermal.Reading, uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return thermal.Reading{C: f.cpu, OK: true}, thermal.Reading{}, f.seq
}

// OCR waits while the CPU's median is at 90 °C or more and resumes at 85 (plan §5.6).
func TestOCRWaitsWhileHot(t *testing.T) {
	th := &fakeThermo{}
	tick := make(chan time.Time)
	rec := &fakeRecognizer{n: 2}
	s, store, _ := newTestService(t, rec, func(o *Options) {
		o.Thermometer = func() Thermometer { return th }
		o.After = func(time.Duration) <-chan time.Time { return tick }
	})
	for range 3 { // the guard's median of three readings
		th.set(92)
		s.hot()
	}
	_, err := s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.NoError(t, err)
	time.Sleep(20 * time.Millisecond)
	rec.mu.Lock()
	waited := rec.waits
	rec.mu.Unlock()
	require.Zero(t, waited, "no image is recognised while hot")
	th.set(88) // under 90 but not 85: still waiting
	tick <- time.Time{}
	th.set(84)
	tick <- time.Time{}
	th.set(84)
	tick <- time.Time{}
	th.set(84)
	go func() {
		for {
			select {
			case tick <- time.Time{}:
			case <-time.After(2 * time.Second):
				return
			}
		}
	}()
	waitState(t, store, domain.OCRReady)
	require.Equal(t, 90.0, HeatLimits().CPUPause)
	require.Equal(t, 85.0, HeatLimits().CPUResume)
}

// The worker saves the track while it works: the first lines are there before the end.
func TestOCRSavesWhileItWorks(t *testing.T) {
	// Each line takes 2 s of (fake) time: the track is saved while it works, every SaveEvery.
	var mu sync.Mutex
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); now = now.Add(2 * time.Second); return now }
	rec := &fakeRecognizer{n: 12}
	s, store, _ := newTestService(t, rec, func(o *Options) { o.Now = clock })
	_, err := s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.NoError(t, err)
	r := waitState(t, store, domain.OCRReady)
	require.Equal(t, 12, r.Stats.Kept)
	store.mu.Lock()
	saves := store.saves
	store.mu.Unlock()
	require.Greater(t, saves, 2, "saved while working, not only at the end")
	require.Less(t, saves, 12, "not on every line")
}

// Review MEDIUM 1: a track of many identical bitmaps (recognised once, so no Tesseract time) in
// reverse time order used to cost minutes of sorting the whole text every 10 lines. Saving sorts
// once per save, saves on a timer, and the text has a cap of lines and bytes.
func TestOCRManyLinesInReverseOrderAreCheap(t *testing.T) {
	rec := &fakeRecognizer{n: 20_000}
	s, store, _ := newTestService(t, rec)
	start := time.Now()
	_, err := s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.NoError(t, err)
	waitState(t, store, domain.OCRReady)
	require.Less(t, time.Since(start), 3*time.Second)
	srt, err := store.ReadSRT(file, 4)
	require.NoError(t, err)
	require.LessOrEqual(t, len(srt), domain.OCRMaxSRTBytes)
	n := strings.Count(string(srt), " --> ")
	require.LessOrEqual(t, n, domain.OCRMaxCues)
	require.Greater(t, n, 1000)
	require.True(t, strings.HasPrefix(string(srt), "1\n00:00:01,000 --> "), "in time order: the earliest line first")
}

// Review LOW 5: a track numbered over 64 (domain.OCRMaxTrack) is refused, not stored.
func TestOCRRefusesTrackNumbersOver64(t *testing.T) {
	s, store, _ := newTestService(t, &fakeRecognizer{n: 1})
	_, err := s.Enqueue(Job{File: file, Track: 65, Lang: "eng"}, "")
	require.ErrorIs(t, err, ErrTrackNumber)
	require.Empty(t, store.List(file))
}

// Review LOW 4: a track whose text went (removed under the folder's cap between reading its row
// and its file) is not found, never an empty "ready" track; one still working has no text yet.
func TestOCRTrackWithoutItsTextIsNotFound(t *testing.T) {
	s, store, _ := newTestService(t, &fakeRecognizer{})
	require.NoError(t, store.SetState(Record{File: file, Track: 4, Lang: "eng", State: domain.OCRReady}))
	_, _, err := s.SRT(file, 4)
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, store.SetState(Record{File: file, Track: 5, Lang: "eng", State: domain.OCRWorking}))
	b, st, err := s.SRT(file, 5)
	require.NoError(t, err)
	require.Empty(t, b)
	require.Equal(t, domain.OCRWorking, st)
}

// Test-server run (#100): a read the debrid CDN cut short ended the run without error and without
// a single display set, and the track was stored "ready" with an empty text (never tried again,
// and translated from nothing). A run that read nothing is now a failure on the retry schedule,
// and a "ready" track stored that way before is run again and isn't settled.
func TestOCRRunThatReadNothingFails(t *testing.T) {
	rec := &fakeRecognizer{n: 0}
	s, store, _ := newTestService(t, rec)
	_, err := s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.NoError(t, err)
	r := waitState(t, store, domain.OCRFailed)
	require.Equal(t, ErrNothingRead.Error(), r.Error)
	require.Equal(t, 1, r.Failures)
	require.False(t, r.RetryAfter.IsZero(), "tried again later (1 h)")
	require.False(t, r.Usable())
}

func TestOCRReadyButEmptyTrackIsRunAgain(t *testing.T) {
	rec := &fakeRecognizer{n: 2}
	s, store, _ := newTestService(t, rec)
	require.NoError(t, store.Save(Record{File: file, Track: 4, Lang: "eng", State: domain.OCRReady}, nil))
	require.False(t, s.Settled(file), "an empty ready track doesn't settle the file")
	st, err := s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.NoError(t, err)
	require.Equal(t, domain.OCRWorking, st)
	r := waitState(t, store, domain.OCRReady)
	require.True(t, r.Usable())
	require.True(t, s.Settled(file))
	require.Equal(t, 1, rec.count())
}

// slowStateStore writes "working" late, like a busy database.
type slowStateStore struct{ *memStore }

func (s slowStateStore) SetState(r Record) error {
	time.Sleep(30 * time.Millisecond)
	return s.memStore.SetState(r)
}

// Review of #376: Enqueue stored "working" after queueing the job, so a run that failed at once
// saved its failure (count and retry time) first and was overwritten: the track stayed "working"
// for ever and ran again with no wait. "working" is stored before the job can run.
func TestOCRFastFailureIsNotOverwrittenByWorking(t *testing.T) {
	store := slowStateStore{newMemStore()}
	s := New(Options{Store: store, Recognizer: &fakeRecognizer{n: 0}})
	s.Start()
	t.Cleanup(s.Close)
	_, err := s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.NoError(t, err)
	require.Eventually(t, func() bool { r, ok := store.Get(file, 4); return ok && r.State == domain.OCRFailed }, 5*time.Second, time.Millisecond)
	time.Sleep(100 * time.Millisecond)
	r, _ := store.Get(file, 4)
	require.Equal(t, domain.OCRFailed, r.State, "still failed")
	require.Equal(t, 1, r.Failures)
	require.True(t, s.Settled(file) || !r.Retryable(time.Now()), "it waits before another run")
}

// Review of #376: an image track with no image at all failed with ErrNothingRead and was read
// again after 1 h, 6 h and 24 h. Two runs in a row that read the whole file and found nothing
// give it up: the file counts as settled.
func TestOCREmptyTrackIsGivenUpAfterTwoRuns(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	rec := &fakeRecognizer{n: 0}
	s, store, _ := newTestService(t, rec, func(o *Options) { o.Now = clock })
	_, err := s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.NoError(t, err)
	r := waitState(t, store, domain.OCRFailed)
	require.Equal(t, 1, r.Failures)
	require.True(t, r.Retryable(clock().Add(2*time.Hour)), "the first empty run is tried again later")

	mu.Lock()
	now = now.Add(2 * time.Hour)
	mu.Unlock()
	st, err := s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.NoError(t, err)
	require.Equal(t, domain.OCRWorking, st)
	require.Eventually(t, func() bool {
		r, _ := store.Get(file, 4)
		return r.State == domain.OCRFailed && r.Failures >= MaxFailures
	}, 5*time.Second, time.Millisecond)
	require.True(t, s.Settled(file), "given up: the file is settled")
	_, err = s.Enqueue(Job{File: file, Track: 4, Lang: "eng"}, "")
	require.ErrorIs(t, err, ErrRetryLater)
	require.Equal(t, 2, rec.count())
}

// #376 review (TestOCRFailureIsRetried failed once in a full run): a run stored its failure and
// only then stopped counting as running, so a retry asked in between (its wait over) was told
// "working" and queued nothing: the retry was lost. The result and the end of the run are one
// step now. Here the run is held right after it stored its failure (its Changed call).
func TestARetryAskedAsTheRunEndsIsNotLost(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	rec := &fakeRecognizer{n: 1, fail: errors.New("the link expired")}
	held := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	s, store, _ := newTestService(t, rec, func(o *Options) {
		o.Now = clock
		o.Changed = func(_ domain.OCRFile, _ int64, st domain.OCRState) {
			if st == domain.OCRFailed {
				once.Do(func() {
					close(held)
					<-release
				})
			}
		}
	})
	job := Job{File: file, Track: 4, Lang: "eng"}
	_, err := s.Enqueue(job, "")
	require.NoError(t, err)
	select {
	case <-held:
	case <-time.After(5 * time.Second):
		t.Fatal("the run never failed")
	}
	mu.Lock()
	now = now.Add(2 * time.Hour) // the retry's wait is over
	mu.Unlock()
	asked := make(chan error, 1)
	go func() {
		_, err := s.Enqueue(job, "")
		asked <- err
	}()
	// Give a wrong "working" answer the time to come back (the fixed Enqueue waits instead).
	select {
	case <-asked:
		asked <- nil
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	require.NoError(t, <-asked)
	require.Eventually(t, func() bool { return rec.count() == 2 }, 5*time.Second, time.Millisecond, "the retry ran")
	require.Eventually(t, func() bool { r, _ := store.Get(file, 4); return r.Failures == 2 }, 5*time.Second, time.Millisecond)
}
