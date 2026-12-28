package application_test

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/infrastructure/files"
	"seanime/internal/modules/subtranslate/infrastructure/llm"
	"seanime/internal/modules/subtranslate/infrastructure/sqlite"
)

// fakeClock: Now is fixed unless moved; After never fires (the loops are woken by pokes).
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeClock) After(time.Duration) <-chan time.Time {
	return make(chan time.Time)
}
func (c *fakeClock) Add(d time.Duration) { c.mu.Lock(); c.now = c.now.Add(d); c.mu.Unlock() }

// fakeExtractor serves made-up files: an English ASS track of n lines every 4 s, optionally a
// Spanish track.
type fakeExtractor struct {
	mu       sync.Mutex
	files    map[string][]domain.Track
	lines    map[string]int
	reads    int
	block    chan struct{}
	failures int
	// partial > 0: emit only the first partial lines, then fail (a block that can't be read).
	partial int
	// partialErr is the error after the partial lines (nil: a format problem).
	partialErr error
	// failWith, when set, is returned before any line.
	failWith error
	// partialSeq, when set, gives the partial count of each reading in turn (the last repeats).
	partialSeq []int
	// clock and starts record when each reading started (fake time).
	clock  *fakeClock
	starts []time.Time
	// tracksBlock, when set, holds every read of a file's tracks until it is closed;
	// tracksReads counts the reads.
	tracksBlock chan struct{}
	tracksReads int
}

func (x *fakeExtractor) add(f domain.FileRef, tracks []domain.Track, lines int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.files == nil {
		x.files, x.lines = map[string][]domain.Track{}, map[string]int{}
	}
	x.files[f.Key()], x.lines[f.Key()] = tracks, lines
}

func (x *fakeExtractor) Tracks(_ context.Context, f domain.FileRef) (application.FileTracks, error) {
	x.mu.Lock()
	x.tracksReads++
	if b := x.tracksBlock; b != nil {
		x.mu.Unlock()
		<-b
		x.mu.Lock()
	}
	defer x.mu.Unlock()
	t, ok := x.files[f.Key()]
	if !ok {
		return application.FileTracks{}, fmt.Errorf("no such file")
	}
	return application.FileTracks{Tracks: t, Headers: map[int]string{3: "[Script Info]\nTitle: x\n\n[V4+ Styles]\nStyle: Default,Arial,20\n"}, Duration: 24 * time.Minute}, nil
}

func (x *fakeExtractor) Lines(ctx context.Context, f domain.FileRef, track int, focus time.Duration, emit func([]domain.Line) error) error {
	x.mu.Lock()
	x.reads++
	if x.clock != nil {
		x.starts = append(x.starts, x.clock.Now())
	}
	n := x.lines[f.Key()]
	block := x.block
	if x.failures > 0 {
		x.failures--
		x.mu.Unlock()
		return fmt.Errorf("network down")
	}
	x.mu.Unlock()
	var all []domain.Line
	for i := 0; i < n; i++ {
		s := time.Duration(i) * 4 * time.Second
		text := fmt.Sprintf("Line number %d: where were you yesterday, my friend?", i)
		if i%10 == 3 {
			text = fmt.Sprintf(`I {\i1}swear{\i0} it was not\Nmy fault %d!`, i)
		}
		if track == 4 { // a Spanish track 1.5 s early
			s -= 1500 * time.Millisecond
			text = fmt.Sprintf("Línea número %d: ¿dónde estabas ayer, amigo?", i)
		}
		all = append(all, domain.Line{ReadOrder: i, Start: s, End: s + 3*time.Second, Style: "Default", Text: text})
	}
	// The part around the focus first, like the real extractor.
	if focus >= 0 {
		sort.SliceStable(all, func(i, j int) bool {
			ni := all[i].Start >= focus-30*time.Second && all[i].Start <= focus+5*time.Minute
			nj := all[j].Start >= focus-30*time.Second && all[j].Start <= focus+5*time.Minute
			return ni && !nj
		})
	}
	x.mu.Lock()
	partial, perr, failWith := x.partial, x.partialErr, x.failWith
	if len(x.partialSeq) > 0 {
		i := min(x.reads-1, len(x.partialSeq)-1)
		partial = x.partialSeq[i]
	}
	x.mu.Unlock()
	if failWith != nil {
		return failWith
	}
	if partial > 0 && partial < len(all) {
		if err := emit(all[:partial]); err != nil {
			return err
		}
		if perr != nil {
			return perr
		}
		return fmt.Errorf("%w: a block that can't be parsed", application.ErrSourceFormat)
	}
	for i := 0; i < len(all); i += 50 {
		end := min(i+50, len(all))
		if err := emit(all[i:end]); err != nil {
			return err
		}
		if block != nil && i == 0 {
			select {
			case <-block:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return nil
}

type recorder struct {
	mu     sync.Mutex
	events []string
	jobs   []string // "client job" of each status and chunk event
}

func (r *recorder) SendTo(client, event string, payload any) {
	r.mu.Lock()
	r.events = append(r.events, client+" "+event)
	switch p := payload.(type) {
	case subtranslate.Chunk:
		r.jobs = append(r.jobs, client+" "+p.JobID)
	case subtranslate.JobStatus:
		r.jobs = append(r.jobs, client+" "+p.JobID)
	}
	r.mu.Unlock()
}

func (r *recorder) jobEvents() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.jobs...)
}

func (r *recorder) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.events...)
}

type prefs map[int64]application.PrefsValues

func (p prefs) Prefs(_ context.Context, id int64) (application.PrefsValues, error) { return p[id], nil }

type harness struct {
	t     *testing.T
	svc   *application.Service
	store *sqlite.Store
	files *files.Files
	// filesPort replaces files as the service's Files when set (before start); storePort does
	// the same for the store.
	filesPort application.Files
	storePort application.Store
	llm       *llm.Fake
	ext       *fakeExtractor
	ev        *recorder
	clock     *fakeClock
	prefs     prefs
	dir       string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWith(t, nil)
}

// newHarnessWith is newHarness with a change to the harness before the service starts.
func newHarnessWith(t *testing.T, setup func(*harness)) *harness {
	t.Helper()
	dir := t.TempDir()
	store, err := sqlite.Open(context.Background(), dir)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	h := &harness{t: t, store: store, files: files.New(dir), llm: &llm.Fake{ModelNames: []string{"equilibrado"}}, ext: &fakeExtractor{},
		ev: &recorder{}, clock: &fakeClock{now: time.Date(2026, 12, 21, 20, 0, 0, 0, time.UTC)}, prefs: prefs{}, dir: dir}
	st := application.DefaultSettings()
	st.Enabled = true
	st.Slots = 2 // the scheduler's two-slot behaviour (the default is 1, for a 4 GB GPU)
	require.NoError(t, store.SaveSettings(context.Background(), st))
	if setup != nil {
		setup(h)
	}
	h.start()
	return h
}

func (h *harness) start() {
	var fp application.Files = h.files
	if h.filesPort != nil {
		fp = h.filesPort
	}
	var sp application.Store = h.store
	if h.storePort != nil {
		sp = h.storePort
	}
	h.svc = application.New(application.Deps{Store: sp, Files: fp, Extractor: h.ext, NewLLM: func(string, string) application.LLM { return h.llm },
		Prefs: h.prefs, Events: h.ev, Clock: h.clock, Log: zerolog.Nop()})
	require.NoError(h.t, h.svc.Start(context.Background()))
	h.t.Cleanup(h.stop)
	require.Eventually(h.t, func() bool { return h.svc.Info(context.Background()).Online }, 5*time.Second, 5*time.Millisecond)
}

func (h *harness) stop() { _ = h.svc.Stop(context.Background()) }

func english() []domain.Track {
	return []domain.Track{{Number: 3, UID: 77, Codec: domain.CodecASS, Languages: []string{"en"}}}
}

func file(n int) domain.FileRef {
	return domain.FileRef{Provider: "torbox", InfoHash: fmt.Sprintf("hash%d", n), FileID: "1", FilePath: "ep.mkv"}
}

func req(f domain.FileRef, profile int64, client string) subtranslate.FileRequest {
	return subtranslate.FileRequest{ProfileID: profile, ClientID: client, Provider: f.Provider, InfoHash: f.InfoHash, FileID: f.FileID,
		FilePath: f.FilePath, MediaID: 100, Episode: 5, Position: 0}
}

func (h *harness) waitDone(jobID string) subtranslate.JobStatus {
	h.t.Helper()
	var st subtranslate.JobStatus
	require.Eventually(h.t, func() bool {
		var err error
		st, err = h.svc.JobStatusFor(context.Background(), jobID, "")
		return err == nil && st.State == subtranslate.StateReady
	}, 60*time.Second, 5*time.Millisecond, "job %s never finished", jobID)
	return st
}

func TestPlayingStartsAJobThatFinishes(t *testing.T) {
	h := newHarness(t)
	f := file(1)
	h.ext.add(f, english(), 60)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.NotEmpty(t, st.JobID, "%+v", st)
	require.True(t, st.AutoTranslate)
	require.Equal(t, 10, st.MaxWaitSec)
	require.Equal(t, domain.TrackNumber, st.Track.Number)
	require.Contains(t, st.Track.Title, "Español latino")
	done := h.waitDone(st.JobID)
	require.Equal(t, 100, done.Progress)
	data, ext, err := h.svc.ResultFile(context.Background(), st.JobID)
	require.NoError(t, err)
	require.Equal(t, "ass", ext)
	require.Contains(t, string(data), "(traducción automática)")
	require.Equal(t, 60, strings.Count(string(data), "Dialogue:"), "same number of events")
	lines, err := h.svc.Lines(context.Background(), st.JobID, 0, "source")
	require.NoError(t, err)
	require.Len(t, lines.Lines, 60)
	require.True(t, lines.Complete)
	for _, l := range lines.Lines {
		require.False(t, l.Pending, "every line translated: %+v", l)
	}
	later, _ := h.svc.Lines(context.Background(), st.JobID, lines.Seq, "source")
	require.Empty(t, later.Lines, "nothing newer than the last seq")
	for _, e := range h.ev.all() {
		require.True(t, strings.HasPrefix(e, "tv1 "), "events only to the device that asked: %s", e)
	}
}

func TestHasSpanishCreatesNoJob(t *testing.T) {
	h := newHarness(t)
	f := file(2)
	h.ext.add(f, append(english(), domain.Track{Number: 4, Codec: domain.CodecASS, Languages: []string{"es"}}), 10)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Equal(t, subtranslate.StateHasSpanish, st.State)
	jobs, _ := h.svc.ListJobs(context.Background(), application.JobFilter{})
	require.Empty(t, jobs, "no row for a file with Spanish")
	_, err := h.svc.Enqueue(context.Background(), application.EnqueueInput{FileRequest: req(f, 1, ""), Reason: domain.ReasonManual})
	require.ErrorIs(t, err, application.ErrHasSpanish)

	g := file(3)
	h.ext.add(g, []domain.Track{{Number: 3, Codec: "S_HDMV/PGS", Languages: []string{"en"}}}, 0)
	require.Equal(t, subtranslate.StateNoSource, h.svc.StreamStatus(context.Background(), req(g, 1, "tv1")).State)
}

func TestTwoProfilesShareOneJob(t *testing.T) {
	h := newHarness(t)
	f := file(4)
	h.ext.add(f, english(), 30)
	a := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	b := h.svc.StreamStatus(context.Background(), req(f, 2, "tv2"))
	require.Equal(t, a.JobID, b.JobID)
	// The variant is a server setting now; another variant is still another job.
	c, err := h.svc.Enqueue(context.Background(), application.EnqueueInput{FileRequest: req(f, 3, "tv3"), Reason: domain.ReasonManual, Target: "es-ES"})
	require.NoError(t, err)
	require.NotEqual(t, a.JobID, c.JobID, "another variant is another job")
	h.waitDone(a.JobID)
	h.waitDone(c.JobID)
}

func ptr[T any](v T) *T { return &v }

func TestAutoTranslateOffOnlyReportsExistingJobs(t *testing.T) {
	h := newHarness(t)
	f := file(5)
	h.ext.add(f, english(), 20)
	h.prefs[9] = application.PrefsValues{AutoTranslate: ptr(false)}
	st := h.svc.StreamStatus(context.Background(), req(f, 9, "tv9"))
	require.Equal(t, subtranslate.StateNone, st.State)
	require.False(t, st.AutoTranslate)
	jobs, _ := h.svc.ListJobs(context.Background(), application.JobFilter{})
	require.Empty(t, jobs)
	// Another profile translates it; the first one then gets the track for free.
	other := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	h.waitDone(other.JobID)
	again := h.svc.StreamStatus(context.Background(), req(f, 9, "tv9"))
	require.Equal(t, other.JobID, again.JobID)
	require.Equal(t, subtranslate.StateReady, again.State)
}

func TestWatchingBeatsPrefetch(t *testing.T) {
	h := newHarness(t)
	gate := make(chan struct{})
	h.llm.SetGate(gate)
	pre, watch := file(6), file(7)
	h.ext.add(pre, english(), 40)
	h.ext.add(watch, english(), 40)
	p, err := h.svc.Prefetch(context.Background(), req(pre, 1, ""))
	require.NoError(t, err)
	// Let the prefetch take both slots, then someone starts watching.
	require.Eventually(t, func() bool { return h.svc.Info(context.Background()).Running == 2 }, 5*time.Second, 5*time.Millisecond)
	w := h.svc.StreamStatus(context.Background(), req(watch, 2, "tv2"))
	var order []string
	var mu sync.Mutex
	h.llm.SetOnBatch(func(r application.BatchRequest, texts map[int]string) (map[int]string, error) {
		mu.Lock()
		order = append(order, fmt.Sprint(len(r.Lines)))
		mu.Unlock()
		return texts, nil
	})
	close(gate) // the two prefetch chunks in flight finish; then the watched job goes first
	st := h.waitDone(w.JobID)
	require.Equal(t, 100, st.Progress)
	ps, _ := h.svc.JobStatusFor(context.Background(), p.JobID, "")
	_ = ps
	h.waitDone(p.JobID)
	jobs, _ := h.svc.ListJobs(context.Background(), application.JobFilter{})
	var wf, pf int64
	for _, j := range jobs {
		if j.ID == w.JobID {
			wf = j.FinishedAt
		} else {
			pf = j.FinishedAt
		}
	}
	require.LessOrEqual(t, wf, pf, "the watched episode finishes first")
}

func TestRestartResumesWithoutTranslatingTwice(t *testing.T) {
	h := newHarness(t)
	f := file(8)
	h.ext.add(f, english(), 80)
	var mu sync.Mutex
	seen := map[int]int{}
	count := func(r application.BatchRequest, texts map[int]string) (map[int]string, error) {
		mu.Lock()
		for _, l := range r.Lines {
			seen[l.ID]++
		}
		mu.Unlock()
		return texts, nil
	}
	h.llm.SetOnBatch(count)
	gate := make(chan struct{}, 100)
	gate <- struct{}{}
	gate <- struct{}{}
	h.llm.SetGate(gate)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Eventually(t, func() bool {
		s, _ := h.svc.JobStatusFor(context.Background(), st.JobID, "tv1")
		return s.Progress > 0
	}, 5*time.Second, 5*time.Millisecond)
	h.stop() // the server stops with chunks in flight
	h.llm.SetGate(nil)
	h.start()
	h.waitDone(st.JobID)
	mu.Lock()
	defer mu.Unlock()
	for id, n := range seen {
		// A line sent in a chunk that was cut off by the stop may go twice; a validated one never.
		require.LessOrEqual(t, n, 2, "line %d", id)
	}
	lines, _ := h.svc.Lines(context.Background(), st.JobID, 0, "source")
	require.Len(t, lines.Lines, 80)
}

func TestLeavingThePlayerStillFinishes(t *testing.T) {
	h := newHarness(t)
	f := file(9)
	h.ext.add(f, english(), 50)
	gate := make(chan struct{})
	h.llm.SetGate(gate)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	h.svc.StopWatching("tv1")
	close(gate)
	h.waitDone(st.JobID)
}

func TestOfflineAndBack(t *testing.T) {
	h := newHarness(t)
	h.llm.SetDown(true)
	f := file(10)
	h.ext.add(f, english(), 20)
	// The health check runs on settings changes; force it by saving the settings again.
	_, err := h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return !h.svc.Info(context.Background()).Online }, 5*time.Second, 5*time.Millisecond)
	require.Equal(t, subtranslate.StateOffline, h.svc.StreamStatus(context.Background(), req(f, 1, "tv1")).State)
	h.llm.SetDown(false)
	_, _ = h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{})
	require.Eventually(t, func() bool { return h.svc.Info(context.Background()).Online }, 5*time.Second, 5*time.Millisecond)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	h.waitDone(st.JobID)
}

func TestSeekMakesTheNewPlaceUrgent(t *testing.T) {
	h := newHarness(t)
	f := file(11)
	h.ext.add(f, english(), 360)
	gate := make(chan struct{})
	h.llm.SetGate(gate)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	// Both W0 requests are held at the first gate (not merely started: a request still on its
	// way would take the second gate below and never finish).
	require.Eventually(t, func() bool { return len(h.llm.Arrived()) == 2 }, 30*time.Second, time.Millisecond)
	require.NoError(t, h.svc.UpdatePosition(st.JobID, "tv1", 1, 10*time.Minute, false))
	h.clock.Add(time.Second) // the seek settles
	// The chunks started after the seek are held at a second gate, so what the scheduler chose
	// is seen whatever order their requests reach the model in (a CI run saw the third chunk's
	// request arrive before the first's).
	gate2 := make(chan struct{})
	h.llm.SetGate(gate2)
	close(gate)
	var next []int
	require.Eventually(t, func() bool {
		next = next[:0]
		for _, r := range h.llm.Arrived() {
			if r.Lines[0].ID > 10 {
				next = append(next, r.Lines[0].ID)
			}
		}
		return len(next) >= 2
	}, 30*time.Second, time.Millisecond)
	sort.Ints(next)
	// The two slots take the urgent window [9:58, 10:40] first, split in two: lines 149–154
	// (9:56–9:59 is still on screen at 9:58) and 155–160.
	require.Equal(t, []int{149, 155}, next[:2], "after the seek the next chunks are the new place's")
	close(gate2)
	h.waitDone(st.JobID)
}

func TestExtractionRetriesThenFinishes(t *testing.T) {
	h := newHarness(t)
	f := file(12)
	h.ext.add(f, english(), 10)
	h.ext.failures = 1
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	// The retry waits 10 s on the job's clock.
	require.Eventually(t, func() bool {
		h.ext.mu.Lock()
		defer h.ext.mu.Unlock()
		return h.ext.reads == 1
	}, 5*time.Second, 5*time.Millisecond)
	h.clock.Add(11 * time.Second)
	_, _ = h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{}) // wake the scheduler
	h.waitDone(st.JobID)
}

func TestCancelAndDelete(t *testing.T) {
	h := newHarness(t)
	f := file(13)
	h.ext.add(f, english(), 30)
	h.llm.SetGate(make(chan struct{}))
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.NoError(t, h.svc.Cancel(context.Background(), st.JobID))
	s, _ := h.svc.JobStatusFor(context.Background(), st.JobID, "")
	require.Equal(t, subtranslate.StateCancelled, s.State)
	require.NoError(t, h.svc.Delete(context.Background(), st.JobID))
	_, err := h.svc.JobStatusFor(context.Background(), st.JobID, "")
	require.ErrorIs(t, err, application.ErrNotFound)
}

// The real retest of a fixed build gave the same `],[83,` lines: they came from the translation
// memory, saved by the run before the fix. A remembered translation with leftovers of the reply
// format is translated again (and the memory overwritten); a clean one is still reused.
func TestMemoryWithFormatLeftoversIsTranslatedAgain(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	line0 := "Line number 0: where were you yesterday, my friend?"
	line1 := "Line number 1: where were you yesterday, my friend?"
	require.NoError(t, h.store.MemoryPut(ctx, 100, "es-419", "equilibrado", map[string]string{
		line0: "¿Dónde estabas ayer, amigo? Línea 0.],[1,",
		line1: "Línea 1 guardada en la memoria, amigo.",
	}))
	f := file(1)
	h.ext.add(f, english(), 12)
	st := h.svc.StreamStatus(ctx, req(f, 1, "tv1"))
	require.NotEmpty(t, st.JobID, "%+v", st)
	h.waitDone(st.JobID)
	data, _, err := h.svc.ResultFile(ctx, st.JobID)
	require.NoError(t, err)
	require.NotContains(t, string(data), "],[")
	require.Contains(t, string(data), "Línea 1 guardada en la memoria, amigo.")
	m, err := h.store.MemoryLookup(ctx, 100, "es-419", []string{line0})
	require.NoError(t, err)
	require.NotEmpty(t, m[line0])
	require.NotContains(t, m[line0], "],[", "the memory is overwritten with the new translation")
}

// Review of #376's translation: a device kept getting the status and lines of a job it had left
// (another release or episode started on it): every viewer stayed in the job and got its events.
// Events go only to the devices watching the job, and a device that starts another file leaves
// its other jobs.
func TestEventsReachOnlyTheDevicesWatchingTheJob(t *testing.T) {
	h := newHarness(t)
	f1, f2 := file(130), file(131)
	h.ext.add(f1, english(), 80)
	h.ext.add(f2, english(), 80)
	first := h.svc.StreamStatus(context.Background(), req(f1, 1, "tv1"))
	second := h.svc.StreamStatus(context.Background(), req(f2, 1, "tv1")) // the device switched release
	require.NotEqual(t, first.JobID, second.JobID)
	// Every send checks, under the service's lock, that the device still watches the job, so
	// nothing of the first job reaches it once the switch returned.
	mark := len(h.ev.jobEvents())
	h.waitDone(second.JobID)
	h.waitDone(first.JobID) // it still finishes in the background
	for _, e := range h.ev.jobEvents()[mark:] {
		require.NotEqual(t, "tv1 "+first.JobID, e, "the device left that job")
	}

	// A device that left the player gets nothing more either.
	g := file(132)
	h.ext.add(g, english(), 80)
	third := h.svc.StreamStatus(context.Background(), req(g, 1, "tv2"))
	h.svc.StopWatching("tv2")
	mark = len(h.ev.jobEvents())
	h.waitDone(third.JobID)
	for _, e := range h.ev.jobEvents()[mark:] {
		require.NotEqual(t, "tv2 "+third.JobID, e, "the device left the player")
	}
}

// gatedFiles holds the first AppendParts (a job's translated lines being saved, after the worker
// picked the event's recipients) until released.
type gatedFiles struct {
	application.Files
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func (g *gatedFiles) AppendParts(jobID string, parts []application.PartLine) error {
	first := false
	g.once.Do(func() { first = true })
	if first {
		close(g.entered)
		<-g.release
	}
	return g.Files.AppendParts(jobID, parts)
}

// #376 review: a chunk whose recipients were picked before the device switched to another
// release (the worker then saves the lines, slowly) must not reach the device afterwards: it
// watches the other file now. Failed about 1 in 10 runs of the test above under -race; here the
// window is held open on purpose.
func TestAnEventPreparedBeforeTheDeviceSwitchedDoesNotReachIt(t *testing.T) {
	gate := &gatedFiles{entered: make(chan struct{}), release: make(chan struct{})}
	h := newHarnessWith(t, func(h *harness) {
		gate.Files = h.files
		h.filesPort = gate
	})
	f1, f2 := file(133), file(134)
	h.ext.add(f1, english(), 40)
	h.ext.add(f2, english(), 40)
	first := h.svc.StreamStatus(context.Background(), req(f1, 1, "tv1"))
	select {
	case <-gate.entered: // the first chunk of the first job: its recipients (tv1) are picked
	case <-time.After(30 * time.Second):
		t.Fatal("the first job never saved a chunk")
	}
	second := h.svc.StreamStatus(context.Background(), req(f2, 1, "tv1"))
	require.NotEqual(t, first.JobID, second.JobID)
	mark := len(h.ev.jobEvents())
	close(gate.release)
	h.waitDone(first.JobID)
	h.waitDone(second.JobID)
	for _, e := range h.ev.jobEvents()[mark:] {
		require.NotEqual(t, "tv1 "+first.JobID, e, "an event prepared before the switch reached the device")
	}
}

// Test server: the same file got two translation jobs, one from an auto-selected start (with
// the file's path) and one from a hand-picked start (without it). Both find the same job now.
func TestTheSameFileWithAndWithoutItsPathIsOneJob(t *testing.T) {
	h := newHarness(t)
	f := file(140)
	h.ext.add(f, english(), 20)
	auto := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	byHand := req(f, 1, "tv1")
	byHand.FilePath = ""
	picked := h.svc.StreamStatus(context.Background(), byHand)
	require.Equal(t, auto.JobID, picked.JobID)
}

// #378: a translation finished before the ASS fix, made from the raw fields of a short-format
// track ("1,0,Default,..."), was served for ever. It is deleted when its file is asked for again
// and made anew; a clean finished translation is kept.
func TestStaleASSTranslationIsMadeAgain(t *testing.T) {
	h := newHarness(t)
	f := file(120)
	h.ext.add(f, english(), 10)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	h.waitDone(st.JobID)

	// Clean: asked again, the same job.
	again := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Equal(t, st.JobID, again.JobID)

	// Made from raw fields (as before the fix): its saved source lines hold them.
	src, ok, err := h.files.LoadSource(st.JobID)
	require.NoError(t, err)
	require.True(t, ok)
	for i := range src.Lines {
		src.Lines[i].Text = fmt.Sprintf("%d,0,Default,%s", i+1, src.Lines[i].Text)
	}
	require.NoError(t, h.files.SaveSource(st.JobID, src))
	// A new service (as after the update): nothing remembered.
	h.stop()
	h.start()
	redo := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.NotEqual(t, st.JobID, redo.JobID, "a new job")
	_, err = h.store.GetJob(context.Background(), st.JobID)
	require.Error(t, err, "the stale job is gone")
	h.waitDone(redo.JobID)
}
