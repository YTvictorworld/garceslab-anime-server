package application

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"golang.org/x/sync/singleflight"
	"seanime/internal/shared/thermal"
	"sync"
	"time"

	"github.com/rs/zerolog"

	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/lang"
	"seanime/internal/modules/subtranslate/domain/markers"
)

// Deps are the service's ports.
type Deps struct {
	Store     Store
	Files     Files
	Extractor Extractor
	// NewLLM builds the model client for a URL and key (settings can change while it runs).
	NewLLM  func(url, apiKey string) LLM
	Quick   QuickTracks
	Prefs   Prefs
	Catalog Catalog
	Resume  Resume
	Opening OpeningFinder
	Finder  ReleaseFinder
	Events  Events
	// Thermometer reads the CPU and GPU temperatures for the thermal guard (nil: no guard).
	Thermometer Thermometer
	Clock       Clock
	Log         zerolog.Logger
	// EnvSettings are settings fixed by environment variables (they win over the saved ones).
	EnvSettings func(s StoredSettings) (StoredSettings, []string)
	// DebugText allows subtitle text in logs (development only).
	DebugText bool
}

// Service runs the subtitle translation: it decides, creates and schedules jobs, talks to the
// model, keeps the files and answers the clients. One scheduler goroutine hands chunks to up to
// Settings.Slots requests at once and one extraction at a time.
type Service struct {
	d     Deps
	langs *lang.Registry

	mu       sync.Mutex
	settings StoredSettings // in force: the saved settings with the environment over them
	stored   StoredSettings // saved: never the environment's values
	fromEnv  []string
	// pendingSyncs are timing corrections found unfinished at start; they run again.
	pendingSyncs []Job
	llm          LLM
	online       bool
	lastErr      string
	checked      time.Time
	models       []string
	live         map[string]*liveJob
	// ended are the jobs that left live in a final state (cancelled, failed, done), marked under
	// s.mu before that state reaches the database: a request working from an older row can't make
	// such a job live again in between (#376 review). Retry clears the mark.
	ended map[string]domain.JobStatus
	// cleanASSJobs are finished ASS jobs whose source lines were checked clean (stale_ass.go).
	cleanASSJobs map[string]bool
	running      int
	extractN     int
	started      bool
	prefetches   []time.Time
	runCtx       context.Context // the loops' context (set by Start)
	// thermal is the guard that pauses translation when the machine runs hot.
	thermal       thermal.Guard
	nextChunkAt   time.Time // no chunk starts before (the pause between batches)
	thermalWarned bool
	// glossaryMu serializes the glossary's read-modify-writes (chunks and the web).
	glossaryMu sync.Mutex
	// tracksFlight shares one read of a file's tracks between requests for the same file at
	// the same moment (the playback start and the "stream ready" event both ask).
	tracksFlight singleflight.Group
	// tracksJoined is called by each asker once it shares a read of a file's tracks, tracksRead
	// by each shared read itself (tests).
	tracksJoined, tracksRead func()

	wake   chan struct{}
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

var _ subtranslate.Service = (*Service)(nil)

// New builds the service (Start loads the settings and the unfinished jobs).
func New(d Deps) *Service {
	if d.Clock == nil {
		d.Clock = realClock{}
	}
	return &Service{d: d, langs: lang.Default(), live: map[string]*liveJob{}, ended: map[string]domain.JobStatus{}, wake: make(chan struct{}, 1), settings: DefaultSettings()}
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Start loads the settings, puts the unfinished jobs back in the queue (a restart loses nothing)
// and starts the scheduler, the health check and the airing queue. It returns quickly.
func (s *Service) Start(ctx context.Context) error {
	st, ok, err := s.d.Store.LoadSettings(ctx)
	if err != nil {
		return err
	}
	if !ok {
		st = DefaultSettings()
	}
	s.applySettings(st)
	if err := s.resume(ctx); err != nil {
		s.d.Log.Warn().Err(err).Msg("subtranslate: could not resume the unfinished jobs")
	}
	runCtx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.cancel = cancel
	s.runCtx = runCtx
	s.started = true
	s.mu.Unlock()
	s.mu.Lock()
	syncs := s.pendingSyncs
	s.pendingSyncs = nil
	s.mu.Unlock()
	for _, j := range syncs {
		j := j
		s.wg.Add(1)
		go func() { defer s.wg.Done(); s.restartSync(j) }()
	}
	if s.d.Thermometer != nil {
		s.wg.Add(1)
		go func() { defer s.wg.Done(); s.thermalLoop(runCtx) }()
	}
	s.wg.Add(3)
	go func() { defer s.wg.Done(); s.schedulerLoop(runCtx) }()
	go func() { defer s.wg.Done(); s.healthLoop(runCtx) }()
	go func() { defer s.wg.Done(); s.airingLoop(runCtx) }()
	s.poke()
	return nil
}

// Stop ends the loops and waits for them (and for the requests in flight, which end with the
// context: their lines are translated again after the next start).
func (s *Service) Stop(ctx context.Context) error {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// poke wakes the scheduler.
func (s *Service) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) applySettings(st StoredSettings) {
	st = st.Normalize()
	s.mu.Lock()
	s.stored = st
	s.mu.Unlock()
	var env []string
	if s.d.EnvSettings != nil {
		st, env = s.d.EnvSettings(st)
		st = st.Normalize()
	}
	s.mu.Lock()
	changed := s.llm == nil || s.settings.URL != st.URL || s.settings.APIKey != st.APIKey
	s.settings = st
	s.fromEnv = env
	if changed && s.d.NewLLM != nil {
		s.llm = s.d.NewLLM(st.URL, st.APIKey)
		s.online = false
		s.checked = time.Time{}
		for _, lj := range s.live {
			lj.translator = nil
		}
	}
	s.mu.Unlock()
}

// Settings returns the settings for the web (no key).
func (s *Service) Settings() subtranslate.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.settings.ForClient()
	out.FromEnv = append([]string(nil), s.fromEnv...)
	return out
}

func (s *Service) current() (StoredSettings, LLM, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings, s.llm, s.online
}

// UpdateSettings saves a patch and applies it at once.
func (s *Service) UpdateSettings(ctx context.Context, p subtranslate.SettingsPatch) (subtranslate.Settings, error) {
	s.mu.Lock()
	next := s.stored.Apply(p)
	s.mu.Unlock()
	if err := s.d.Store.SaveSettings(ctx, next); err != nil {
		return subtranslate.Settings{}, err
	}
	s.applySettings(next)
	s.mu.Lock()
	if s.cancel != nil {
		s.wg.Add(1)
		go func() { defer s.wg.Done(); s.checkHealth(context.Background()) }()
	}
	s.mu.Unlock()
	s.poke()
	return s.Settings(), nil
}

// WaitTimeout implements subtranslate.Service.
func (s *Service) WaitTimeout() time.Duration {
	st, _, _ := s.current()
	return time.Duration(st.MaxWaitSec) * time.Second
}

func (s *Service) healthLoop(ctx context.Context) {
	for {
		s.checkHealth(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.d.Clock.After(60 * time.Second):
		}
	}
}

// checkHealth asks the server for its models: online or offline (plan §10.4).
func (s *Service) checkHealth(ctx context.Context) {
	st, llm, _ := s.current()
	if !st.Enabled || llm == nil {
		s.mu.Lock()
		s.online = false
		s.mu.Unlock()
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	models, err := llm.Models(cctx)
	cancel()
	s.mu.Lock()
	was := s.online
	s.checked = s.d.Clock.Now()
	if err != nil {
		s.online = false
		s.lastErr = MsgUnavailable
	} else {
		// The server answers. A model that failed to start keeps its message until a request
		// works again; the jobs try again now.
		s.online, s.models = true, models
		if s.lastErr != MsgModelFailed {
			s.lastErr = ""
		}
	}
	now := s.online
	s.mu.Unlock()
	if was != now {
		s.d.Log.Info().Bool("online", now).Msg("subtranslate: translation server status changed")
		s.poke()
	}
}

// Info is the live state for Settings → Translation.
func (s *Service) Info(ctx context.Context) subtranslate.ServiceInfo {
	s.mu.Lock()
	info := subtranslate.ServiceInfo{Enabled: s.settings.Enabled, Online: s.online, Models: append([]string(nil), s.models...),
		LastError: s.lastErr, Running: s.running, ThermalPaused: s.thermal.Paused()}
	if c, ok, g, gok := s.thermal.Medians(); ok || gok {
		if ok {
			info.CPUTempC = c
		}
		if gok {
			info.GPUTempC = g
		}
	}
	if !s.checked.IsZero() {
		info.CheckedAt = s.checked.Unix()
	}
	for _, lj := range s.live {
		switch lj.priority(s.d.Clock.Now()) {
		case 0:
			info.Queued++
		case 1:
			info.Finishing++
		case 3:
			info.Prefetches++
		default:
			info.Queued++
		}
	}
	s.mu.Unlock()
	jobs, err := s.d.Store.ListJobs(ctx, JobFilter{})
	if err == nil {
		var total int64
		for _, j := range jobs {
			if j.Status == "done" {
				info.Stored++
				total += s.d.Files.Size(j.ID)
			}
		}
		info.StoredMB = float64(total) / (1 << 20)
	}
	return info
}

// TestConnection checks the server and translates one sample line.
func (s *Service) TestConnection(ctx context.Context) subtranslate.TestResult {
	st, llm, _ := s.current()
	if llm == nil {
		return subtranslate.TestResult{Error: "no translation server configured"}
	}
	start := s.d.Clock.Now()
	models, err := llm.Models(ctx)
	if err != nil {
		return subtranslate.TestResult{Error: MsgUnavailable}
	}
	pair, _ := s.langs.NewPair("en", st.DefaultTarget)
	tr := &ChunkTranslator{LLM: llm, Pair: pair, Preset: presetOrDefault(st.DefaultPreset), Model: st.ModelFor(st.DefaultPreset), Log: s.d.Log, ContextTokens: st.ContextTokens}
	res, stats, _, err := tr.TranslateChunk(ctx, ChunkInput{Lines: []ChunkLine{{ID: 0, End: 2 * time.Second, Masked: maskSample()}}})
	out := subtranslate.TestResult{Models: models, Millis: s.d.Clock.Now().Sub(start).Milliseconds()}
	if err != nil {
		out.Error = "the model did not answer"
		if errors.Is(err, ErrModelFailed) {
			out.Error = MsgModelFailed
		}
		s.noteModelResult(err)
		return out
	}
	if stats.Requests == 0 && stats.FailedRequests > 0 {
		// Every request failed without an answer: not a translation that failed the checks.
		out.Error = "the model did not answer"
		return out
	}
	s.noteModelResult(nil)
	out.OK = len(res) == 1 && !res[0].Fallback
	if len(res) == 1 {
		out.Sample = res[0].Final
	}
	if stats.Usage.PredictedMS > 0 {
		out.TokensPerSecond = float64(stats.Usage.CompletionTokens) / (stats.Usage.PredictedMS / 1000)
	}
	if !out.OK {
		out.Error = "the model answered, but the sample line did not pass the checks"
	}
	return out
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

// ErrDisabled: the service is off.
var ErrDisabled = errors.New("subtitle translation is off on this server")

func maskSample() markers.Masked {
	return markers.Masked{Text: "Where were you? I waited for you at the station!"}
}

// Warm loads the default model while a profile with automatic translation waits for its stream
// (plan §6bis: the load hides behind the release search).
func (s *Service) Warm(ctx context.Context, profileID int64) {
	st, llm, online := s.current()
	if !st.Enabled || !online || llm == nil || !s.prefsFor(ctx, profileID).AutoTranslate {
		return
	}
	// The thermal guard holds new chunks: loading the model now would only take GPU memory from
	// the video converter until it cools (#376 review).
	if s.thermal.Paused() {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_ = llm.Warm(cctx, st.ModelFor(st.DefaultPreset))
}

// noteModelResult records on the settings page whether the model runs (nil: it answered).
func (s *Service) noteModelResult(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case err == nil:
		if s.lastErr == MsgModelFailed {
			s.lastErr = ""
		}
	case errors.Is(err, ErrModelFailed):
		s.lastErr = MsgModelFailed
	}
}
