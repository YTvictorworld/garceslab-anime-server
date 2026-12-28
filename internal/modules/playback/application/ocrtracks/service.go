// Package ocrtracks schedules the OCR of image subtitle tracks (plan #100, §5): once per file and
// track, one track at a time in the background, waiting while the server is too hot, keeping
// each track's state (working, ready, failed) and its text where players and translation read it.
package ocrtracks

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"seanime/internal/modules/playback/domain"
	"seanime/internal/shared/thermal"
)

const (
	// RequestsPerMinute is how many OCR requests one client may make a minute (plan §8.4).
	RequestsPerMinute = 5
	// HeatEvery is how often the CPU temperature is read while the worker waits.
	HeatEvery = 5 * time.Second
	// SaveEvery is how often the worker saves a track while it works (the first lines are there
	// within seconds; saving sorts and writes the whole text, so it isn't done per line).
	SaveEvery = 5 * time.Second
)

// HeatLimits: OCR waits at a CPU median of 90 °C and resumes at 85 (plan §5.6). The GPU isn't
// used by OCR, so its limits are out of reach.
func HeatLimits() thermal.Limits {
	return thermal.Limits{CPUPause: 90, CPUResume: 85, GPUPause: 1000, GPUResume: 999}
}

// Job is one track to recognise.
type Job struct {
	File  domain.OCRFile
	Track int64
	// Lang is Tesseract's language ("eng", "fra", "spa").
	Lang string
	// Input is how the recognizer reads the file (opaque here).
	Input any
	// From is where the viewer is, in bytes: those lines come first.
	From int64
}

// Stats count a track's lines.
type Stats struct {
	Kept, Dropped, Skipped int
}

// Recognizer reads a track and recognises its images. It calls wait before each image (the heat
// wait) and progress with every cue so far.
type Recognizer interface {
	Run(ctx context.Context, job Job, wait func(context.Context) error, progress func([]domain.OCRCue, Stats)) error
}

// Record is a track's stored state.
type Record struct {
	File   domain.OCRFile
	Track  int64
	Lang   string
	State  domain.OCRState
	Stats  Stats
	Bytes  int64
	Error  string
	Update time.Time
	// Failures counts the failed runs in a row; RetryAfter is when a failed track may run again.
	Failures   int
	RetryAfter time.Time
}

// MaxFailures is how many failed runs in a row make the OCR give a track up.
const MaxFailures = 4

// RetryDelay is how long a track waits after its n-th failure in a row: 1 h, 6 h, then 24 h.
func RetryDelay(failures int) time.Duration {
	switch {
	case failures <= 1:
		return time.Hour
	case failures == 2:
		return 6 * time.Hour
	default:
		return 24 * time.Hour
	}
}

// Usable reports whether a track is ready with something read from it: a "ready" track whose run
// saw no display set at all (a read cut short before the test-server fix stored those as ready,
// with an empty text) is run again and isn't shown or translated.
func (r Record) Usable() bool {
	return r.State == domain.OCRReady && r.Stats.Kept+r.Stats.Dropped+r.Stats.Skipped > 0
}

// ErrNothingRead: a run read no display set of the track (a read the service cut short shows as
// one): a failure, tried again on the RetryDelay schedule, never an empty "ready" track.
var ErrNothingRead = errors.New("ocr: no image subtitle was read from the track")

// Retryable reports whether a failed track may run again now (a track that isn't failed may).
func (r Record) Retryable(now time.Time) bool {
	if r.State != domain.OCRFailed {
		return true
	}
	return r.Failures < MaxFailures && !now.Before(r.RetryAfter)
}

// Store keeps the tracks' states and texts.
type Store interface {
	Get(file domain.OCRFile, track int64) (Record, bool)
	List(file domain.OCRFile) []Record
	Save(r Record, srt []byte) error
	SetState(r Record) error
	// ReadSRT returns a track's text, ErrNoText when there is none.
	ReadSRT(file domain.OCRFile, track int64) ([]byte, error)
	Touch(file domain.OCRFile, track int64)
}

// Thermometer is the server's shared temperature reader.
type Thermometer interface {
	Read() (cpu, gpu thermal.Reading, seq uint64)
}

// Logger records what the worker did, per file.
type Logger interface {
	OCRDone(job Job, stats Stats, took time.Duration, err error)
}

// Options are the service's ports.
type Options struct {
	Store      Store
	Recognizer Recognizer
	// Thermometer returns the shared reader (nil: no heat wait).
	Thermometer func() Thermometer
	// Changed hears a track's new state (the players are told, plan §8.3).
	// It may run while the service holds its lock (Enqueue's "working"): it must not call back
	// into the service.
	Changed func(file domain.OCRFile, track int64, state domain.OCRState)
	Logger  Logger
	Now     func() time.Time
	// After is the clock's timer (nil: time.After).
	After func(time.Duration) <-chan time.Time
}

// Service is the OCR worker.
type Service struct {
	opts Options

	mu      sync.Mutex
	queue   []Job
	running map[string]bool // file key + track: queued or running
	owner   map[string]string
	busy    map[string]string // owner (a session) → its job's key
	recent  map[string][]time.Time
	wake    chan struct{}
	stop    chan struct{}
	done    chan struct{}
	guard   thermal.Guard
	seq     uint64
	started bool
}

// New makes the service; Start runs its worker.
func New(opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.After == nil {
		opts.After = time.After
	}
	return &Service{opts: opts, running: map[string]bool{}, owner: map[string]string{}, busy: map[string]string{},
		recent: map[string][]time.Time{}, wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{})}
}

func jobKey(f domain.OCRFile, track int64) string { return fmt.Sprintf("%s/%d", f.Key(), track) }

var (
	// ErrRateLimited: the client asked too often (5 a minute, plan §8.4).
	ErrRateLimited = errors.New("too many OCR requests")
	// ErrTrackNumber: a track number over domain.OCRMaxTrack (the demuxer can't select it).
	ErrTrackNumber = errors.New("the OCR can't read tracks numbered over 64")
	// ErrRetryLater: the track failed lately and waits before it is tried again (RetryDelay), or
	// failed MaxFailures times in a row and is given up.
	ErrRetryLater = errors.New("this track's OCR failed lately; it is tried again later")
	// ErrBusy: this session already has an OCR running (one at a time per session).
	ErrBusy = errors.New("an OCR of this playback is already running")
)

// Enqueue asks for a track's OCR. It does nothing when the track is done or already queued
// (once per file); a failed track is tried again. owner (a session id, "" for none) may have one
// queued or running OCR at a time.
func (s *Service) Enqueue(job Job, owner string) (domain.OCRState, error) {
	if !job.File.Valid() || job.Track <= 0 {
		return "", errors.New("no file to recognise")
	}
	if !domain.OCRTrackSupported(job.Track) {
		return "", ErrTrackNumber
	}
	if _, ok := domain.OCRLanguage(job.Lang); !ok {
		return "", fmt.Errorf("no OCR for language %q", job.Lang)
	}
	key := jobKey(job.File, job.Track)
	failures, lastError := 0, ""
	// The stored record is read under s.mu: a run stores its result and stops counting as
	// running in one step under s.mu (run), so a request never sees a finished run as still
	// running (it then queued nothing and the retry was lost).
	s.mu.Lock()
	if rec, ok := s.opts.Store.Get(job.File, job.Track); ok {
		failures, lastError = rec.Failures, rec.Error
		if rec.Usable() {
			s.mu.Unlock()
			return domain.OCRReady, nil
		}
		if !rec.Retryable(s.opts.Now()) {
			s.mu.Unlock()
			return domain.OCRFailed, ErrRetryLater
		}
	}
	if s.running[key] {
		s.mu.Unlock()
		return domain.OCRWorking, nil
	}
	if owner != "" {
		if other, ok := s.busy[owner]; ok && s.running[other] {
			s.mu.Unlock()
			return "", ErrBusy
		}
		s.busy[owner] = key
		s.owner[key] = owner
	}
	s.running[key] = true
	// "working" is stored before the job can run: stored after, it overwrote the result of a
	// run that failed at once (a failure count and a retry time), and the track stayed
	// "working" for ever and ran again with no wait (review of #376).
	// The last run's error is kept with its failure count: two empty runs in a row give an empty
	// track up (run).
	_ = s.opts.Store.SetState(Record{File: job.File, Track: job.Track, Lang: job.Lang, State: domain.OCRWorking, Update: s.opts.Now(),
		Failures: failures, Error: lastError})
	// Told before it can run too, so "working" never comes after the run's own "failed" or
	// "ready". It runs under s.mu: Options.Changed must not call back into the service.
	s.changed(job.File, job.Track, domain.OCRWorking)
	s.queue = append(s.queue, job)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return domain.OCRWorking, nil
}

// Allow counts a client's request: false past RequestsPerMinute in the last minute.
func (s *Service) Allow(clientID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opts.Now()
	kept := s.recent[clientID][:0]
	for _, t := range s.recent[clientID] {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	if len(kept) >= RequestsPerMinute {
		s.recent[clientID] = kept
		return false
	}
	s.recent[clientID] = append(kept, now)
	return true
}

// Settled reports whether a file needs no new OCR run now: one of its tracks is ready, or failed
// and waits (or was given up). A start then doesn't read the file's header again.
func (s *Service) Settled(file domain.OCRFile) bool {
	now := s.opts.Now()
	for _, r := range s.Tracks(file) {
		if r.Usable() || (r.State == domain.OCRFailed && !r.Retryable(now)) {
			return true
		}
	}
	return false
}

// Tracks lists a file's OCR tracks and their states.
func (s *Service) Tracks(file domain.OCRFile) []Record {
	if !file.Valid() {
		return nil
	}
	return s.opts.Store.List(file)
}

// SRT returns a track's text (what is recognised so far while it works).
func (s *Service) SRT(file domain.OCRFile, track int64) ([]byte, domain.OCRState, error) {
	rec, ok := s.opts.Store.Get(file, track)
	if !ok {
		return nil, "", ErrNotFound
	}
	b, err := s.opts.Store.ReadSRT(file, track)
	if errors.Is(err, ErrNoText) {
		if rec.State == domain.OCRWorking {
			return []byte{}, rec.State, nil // nothing recognised yet
		}
		// The text went (removed under the folder's cap since the row was read): never an
		// empty "ready" track.
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, rec.State, err
	}
	s.opts.Store.Touch(file, track)
	return b, rec.State, nil
}

// ErrNotFound: no OCR track for this file and track.
var ErrNotFound = errors.New("no such OCR track")

// ErrNoText: the store has no text for a track (Store.ReadSRT).
var ErrNoText = errors.New("no OCR text stored for this track")

func (s *Service) changed(f domain.OCRFile, track int64, st domain.OCRState) {
	if s.opts.Changed != nil {
		s.opts.Changed(f, track, st)
	}
}

// Start runs the worker until Close.
func (s *Service) Start() {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()
	go s.loop()
}

// Close stops the worker (the running job is cancelled; its track stays "working" until it is
// asked for again).
func (s *Service) Close() {
	s.mu.Lock()
	started := s.started
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
	s.mu.Unlock()
	if started {
		<-s.done
	}
}

func (s *Service) next() (Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return Job{}, false
	}
	j := s.queue[0]
	s.queue = s.queue[1:]
	return j, true
}

func (s *Service) loop() {
	defer close(s.done)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-s.stop
		cancel()
	}()
	for {
		job, ok := s.next()
		if !ok {
			select {
			case <-s.stop:
				return
			case <-s.wake:
				continue
			}
		}
		s.run(ctx, job)
		if ctx.Err() != nil {
			return
		}
	}
}

// run recognises one track, saving it as it goes.
func (s *Service) run(ctx context.Context, job Job) {
	key := jobKey(job.File, job.Track)
	// finishLocked stops counting the job as running. Called with s.mu held.
	finishLocked := func() {
		delete(s.running, key)
		if o, ok := s.owner[key]; ok {
			delete(s.owner, key)
			if s.busy[o] == key {
				delete(s.busy, o)
			}
		}
	}
	defer func() {
		s.mu.Lock()
		finishLocked() // the server stops, or a panic: nothing is left running (idempotent)
		s.mu.Unlock()
	}()
	start := s.opts.Now()
	rec := Record{File: job.File, Track: job.Track, Lang: job.Lang, State: domain.OCRWorking}
	prevFailures, prevError := 0, ""
	if old, ok := s.opts.Store.Get(job.File, job.Track); ok {
		prevFailures, prevError = old.Failures, old.Error
	}
	rec.Failures = prevFailures
	lastSave := start
	savedCues := 0
	var last []domain.OCRCue
	var lastStats Stats
	save := func(cues []domain.OCRCue, st Stats, state domain.OCRState) {
		rec.Stats, rec.State, rec.Update = st, state, s.opts.Now()
		_ = s.opts.Store.Save(rec, []byte(domain.FormatSRT(domain.SortOCRCues(cues))))
	}
	err := s.opts.Recognizer.Run(ctx, job, s.waitCool, func(cues []domain.OCRCue, st Stats) {
		last, lastStats = cues, st
		if now := s.opts.Now(); len(cues) > savedCues && now.Sub(lastSave) >= SaveEvery {
			lastSave, savedCues = now, len(cues)
			save(cues, st, domain.OCRWorking)
		}
	})
	if ctx.Err() != nil {
		return // the server stops
	}
	if err == nil && lastStats.Kept+lastStats.Dropped+lastStats.Skipped == 0 {
		err = ErrNothingRead
	}
	if err != nil {
		rec.Error = err.Error()
		rec.Failures = prevFailures + 1
		if errors.Is(err, ErrNothingRead) && prevError == ErrNothingRead.Error() {
			// Read to the end twice without an error and without one image: the track is empty,
			// not unreadable. It is given up now instead of read again for days (review of #376).
			rec.Failures = max(rec.Failures, MaxFailures)
		}
		rec.RetryAfter = s.opts.Now().Add(RetryDelay(rec.Failures))
	} else {
		rec.Failures, rec.RetryAfter = 0, time.Time{}
	}
	final := domain.OCRReady
	if err != nil {
		final = domain.OCRFailed
	}
	// The result is stored, told and the job stops running in one step under s.mu (Enqueue reads
	// the record under s.mu too). Options.Changed must not call back into the service.
	s.mu.Lock()
	save(last, lastStats, final)
	s.changed(job.File, job.Track, final)
	finishLocked()
	s.mu.Unlock()
	if s.opts.Logger != nil {
		s.opts.Logger.OCRDone(job, lastStats, s.opts.Now().Sub(start), err)
	}
}

// waitCool waits while the CPU's median is at or over 90 °C, until it is at or under 85 (plan
// §5.6). A sensor that can't be read doesn't hold OCR back.
func (s *Service) waitCool(ctx context.Context) error {
	for s.hot() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.opts.After(HeatEvery):
		}
	}
	return ctx.Err()
}

func (s *Service) hot() bool {
	if s.opts.Thermometer == nil {
		return false
	}
	th := s.opts.Thermometer()
	if th == nil {
		return false
	}
	cpu, gpu, seq := th.Read()
	s.mu.Lock()
	defer s.mu.Unlock()
	if seq == s.seq {
		return s.guard.Paused()
	}
	s.seq = seq
	return s.guard.Add(cpu, gpu, HeatLimits())
}
