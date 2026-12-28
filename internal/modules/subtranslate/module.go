// Package subtranslate wires the automatic subtitle translation module (Garceslab Anime): Spanish
// subtitles made on the server by a local language model when a file has none
// (docs/features/subtitle-translation.md). Only internal/host imports it.
package subtranslate

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"

	library "seanime/internal/modules/library/contracts"
	playback "seanime/internal/modules/playback/contracts"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/modules/subtranslate/application"
	contracts "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/infrastructure/extract"
	"seanime/internal/modules/subtranslate/infrastructure/files"
	"seanime/internal/modules/subtranslate/infrastructure/llm"
	"seanime/internal/modules/subtranslate/infrastructure/ocrsource"
	"seanime/internal/modules/subtranslate/infrastructure/source"
	"seanime/internal/modules/subtranslate/infrastructure/sqlite"
	"seanime/internal/modules/subtranslate/webapi"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/logging"
	"seanime/internal/shared/thermal"
)

// Deps are what the module needs; host fills them (nil ports: that part is off).
type Deps struct {
	Logger  zerolog.Logger
	Bus     *eventbus.Bus
	DataDir string
	// Provider is the debrid service in use (the files are read through it).
	Provider source.Provider
	// TrackCache is the release's track probe cache (nil: none).
	TrackCache releases.TrackProbeCache
	Prefs      application.Prefs
	Catalog    application.Catalog
	Resume     application.Resume
	Opening    application.OpeningFinder
	Finder     application.ReleaseFinder
	Events     application.Events
	// ClientID reads a request's device id.
	ClientID func(c echo.Context) string
	// Getenv reads the SEANIME_SUBTRANSLATE_* variables (nil: os.Getenv).
	Getenv func(string) string
	// Thermometer is the server's shared temperature reader (internal/shared/thermal; nil: the
	// module reads the sensors itself, from the SEANIME_SUBTRANSLATE_* variables).
	Thermometer application.Thermometer
	// OCR is the playback module's OCR text tracks of image subtitles (#100 §5.4; nil: none): a
	// ready one is a source like any English or French text track.
	OCR playback.OCRTracks
}

// Module is the subtitle translation module.
type Module struct {
	d       Deps
	log     zerolog.Logger
	store   *sqlite.Store
	service *application.Service
	handler *webapi.Handler
	subs    []func()
	cancel  context.CancelFunc
	// streamStatus answers a playing file's translation state (nil: the service's StreamStatus;
	// tests replace it).
	streamStatus func(context.Context, contracts.FileRequest) contracts.JobStatus
	// warm loads the language model for a profile (nil: the service's Warm; tests replace it).
	warm func(ctx context.Context, profileID int64)
	// stopWatching forgets the device's watched job (nil: the service's StopWatching; tests
	// replace it).
	stopWatching func(clientID string)
	done         chan struct{}
}

// New builds the module; Start opens its database.
func New(d Deps) *Module {
	if d.Getenv == nil {
		d.Getenv = os.Getenv
	}
	return &Module{d: d, log: logging.ForModule(d.Logger, "subtranslate")}
}

// Name implements host.Module.
func (m *Module) Name() string { return "subtranslate" }

// Routes implements host.Module.
func (m *Module) Routes(v1 *echo.Group) {
	m.ensure()
	if m.handler != nil {
		m.handler.Routes(v1)
	}
}

// ensure opens the database and builds the service (once).
func (m *Module) ensure() {
	if m.service != nil {
		return
	}
	store, err := sqlite.Open(context.Background(), m.d.DataDir)
	if err != nil {
		m.log.Error().Err(err).Msg("subtranslate: could not open subtranslate.db; translation is off")
		return
	}
	m.store = store
	x := extract.New(extract.Options{Logger: &m.log, AllowScan: false})
	src := ocrsource.New(source.New(m.d.Provider, x, m.d.TrackCache), m.d.OCR)
	events := m.d.Events
	if events == nil {
		events = noEvents{}
	}
	m.service = application.New(application.Deps{
		Store: store, Files: files.New(m.d.DataDir), Extractor: src, Quick: src,
		NewLLM: func(url, key string) application.LLM { return llm.NewService(url, key) },
		Prefs:  m.d.Prefs, Catalog: m.d.Catalog, Resume: m.d.Resume, Opening: m.d.Opening, Finder: m.d.Finder,
		Events: events, Log: m.log, EnvSettings: envSettings(m.d.Getenv),
		Thermometer: m.thermometer(),
		DebugText:   m.d.Getenv("SEANIME_SUBTRANSLATE_DEBUG_TEXT") == "1",
	})
	m.handler = webapi.NewHandler(m.service, m.d.ClientID)
}

// thermometer is the shared reader host passed, else one of the module's own.
func (m *Module) thermometer() application.Thermometer {
	if m.d.Thermometer != nil {
		return m.d.Thermometer
	}
	return ThermometerFromEnv(m.d.Getenv)
}

// ThermometerFromEnv is the server's temperature reader, configured by the
// SEANIME_SUBTRANSLATE_THERMAL_DIR, _HWMON_DIR and _GPU_TEMP_FILE variables (the GPU file is the
// one the language model container's sidecar writes, /llm-status/gpu-temp by default). host
// makes one and gives it to the subtitle translation and to video conversion (#100), so the
// sensors are read once for both.
func ThermometerFromEnv(getenv func(string) string) *thermal.Shared {
	if getenv == nil {
		getenv = os.Getenv
	}
	return thermal.NewShared(thermal.New(thermal.Config{
		ThermalDir: getenv("SEANIME_SUBTRANSLATE_THERMAL_DIR"),
		HwmonDir:   getenv("SEANIME_SUBTRANSLATE_HWMON_DIR"),
		GPUFile:    gpuTempFile(getenv),
	}), 0, nil)
}

type noEvents struct{}

func (noEvents) SendTo(string, string, any) {}

// Start implements host.Module: the service's loops and the event subscriptions.
func (m *Module) Start(ctx context.Context) error {
	m.ensure()
	if m.service == nil {
		return nil
	}
	if err := m.service.Start(ctx); err != nil {
		return err
	}
	if m.d.Bus == nil {
		return nil
	}
	return m.listen()
}

// listen subscribes to the playback events and runs their loop until Stop.
func (m *Module) listen() error {
	status := m.streamStatus
	if status == nil {
		status = m.service.StreamStatus
	}
	warm := m.warm
	if warm == nil {
		warm = m.service.Warm
	}
	stopWatching := m.stopWatching
	if stopWatching == nil {
		stopWatching = m.service.StopWatching
	}
	runCtx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.done = make(chan struct{})
	readyCh, err1 := eventbus.Subscribe(m.d.Bus, eventbus.NewTopic[playback.StreamEvent](playback.StreamReadyTopic), eventbus.Options{Name: "subtranslate.stream-ready", Buffer: 32})
	stopped, err3 := eventbus.Subscribe(m.d.Bus, eventbus.NewTopic[playback.StreamStoppedEvent](playback.StreamStoppedTopic), eventbus.Options{Name: "subtranslate.stream-stopped", Buffer: 32})
	next, err4 := eventbus.Subscribe(m.d.Bus, eventbus.NewTopic[playback.NextEpisodeEvent](playback.NextEpisodePreparedTopic), eventbus.Options{Name: "subtranslate.next-episode", Buffer: 16})
	progress, err5 := eventbus.Subscribe(m.d.Bus, eventbus.NewTopic[library.EpisodeProgressEvent](library.EpisodeProgressTopic), eventbus.Options{Name: "subtranslate.progress", Buffer: 64})
	ocrReady, err6 := eventbus.Subscribe(m.d.Bus, eventbus.NewTopic[playback.OCRTrackReadyEvent](playback.OCRTrackReadyTopic), eventbus.Options{Name: "subtranslate.ocr-ready", Buffer: 16})
	for _, err := range []error{err1, err3, err4, err5, err6} {
		if err != nil {
			cancel()
			return err
		}
	}
	m.subs = []func(){readyCh.Unsubscribe, stopped.Unsubscribe, next.Unsubscribe, progress.Unsubscribe, ocrReady.Unsubscribe}
	// Slow work (reading a file's header, loading the model) runs in its own goroutine with a
	// time limit, so the quick events (a device leaving, positions) are never stuck behind it.
	var workers sync.WaitGroup
	var warming atomic.Bool
	slowFrom := func(parent context.Context, limit time.Duration, f func(ctx context.Context)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			ctx, cancel := context.WithTimeout(parent, limit)
			defer cancel()
			f(ctx)
		}()
	}
	slow := func(limit time.Duration, f func(ctx context.Context)) { slowFrom(runCtx, limit, f) }
	// statusThenWarm asks a playing file's translation state and loads the language model only
	// when a job of it is about to need it (queued or reading its source lines). It used to load
	// on every stream start ("resolving") of a profile with automatic translation, also for a
	// file already translated or with Spanish: 2.9 of the GPU's 4 GB for the model's 5 minutes,
	// taken from the video converter (#376 review). Now the model is loaded only when the
	// translation itself is going to load it anyway, so warming never adds GPU memory of its own.
	statusThenWarm := func(ctx context.Context, ev playback.StreamEvent) {
		st := status(ctx, fileRequest(ev))
		if ctx.Err() != nil || !needsModelSoon(st) || !warming.CompareAndSwap(false, true) {
			return
		}
		defer warming.Store(false)
		warm(ctx, ev.ProfileID)
	}
	// The "stream ready" work of each device: a newer stream of the same device cancels the
	// older one's, so a slow answer for the previous file can't make the device watch it again
	// (and leave the file it watches now).
	readyWork := newReadyTracker(runCtx)
	go func() {
		defer close(m.done)
		defer workers.Wait()
		for {
			select {
			case <-runCtx.Done():
				return
			case ev := <-readyCh.C():
				// The playback start asks StreamStatus itself (the payload of the link); this
				// covers the players that don't: the job starts all the same.
				readyWork.setPlaying(ev)
				parent, done := readyWork.begin(ev.ClientID)
				slowFrom(parent, 2*time.Minute, func(ctx context.Context) {
					defer done()
					statusThenWarm(ctx, ev)
				})
			case ev := <-ocrReady.C():
				// An image track of a playing file became text: the file has a source now. OCR runs
				// for minutes, past the stream that asked for it: a track of a file the device no
				// longer plays (it moved to another episode, or left the player) is dropped, so it
				// neither cancels the current stream's work nor makes the device watch the old file.
				// Otherwise it is bound to the device's ready work, like "stream ready".
				if !readyWork.isPlaying(ev.Stream) {
					continue
				}
				parent, done := readyWork.begin(ev.Stream.ClientID)
				slowFrom(parent, 2*time.Minute, func(ctx context.Context) {
					defer done()
					statusThenWarm(ctx, ev.Stream)
				})
			case ev := <-stopped.C():
				// The device left the player: a header read still running for its stream must
				// not make it watch that file again afterwards.
				readyWork.cancel(ev.ClientID)
				stopWatching(ev.ClientID)
			case ev := <-next.C():
				slow(5*time.Minute, func(ctx context.Context) { m.onNextEpisode(ctx, ev) })
			case ev := <-progress.C():
				m.service.UpdateEpisodePosition(ev.ProfileID, ev.MediaID, ev.Episode, time.Duration(ev.Position*float64(time.Second)))
			}
		}
	}()
	return nil
}

// needsModelSoon reports whether a job in this state is about to load the language model: queued
// for the GPU or reading its source lines. Done, translating (the model is loaded already),
// Spanish in the file, nothing to translate, off or failed: no.
func needsModelSoon(st contracts.JobStatus) bool {
	// "Queued" without a job is a start refused for now (too many live jobs): nothing runs.
	return st.JobID != "" && (st.State == contracts.StateQueued || st.State == contracts.StateExtracting)
}

func fileRequest(ev playback.StreamEvent) contracts.FileRequest {
	return contracts.FileRequest{ProfileID: ev.ProfileID, ClientID: ev.ClientID, Provider: ev.Provider, InfoHash: ev.InfoHash,
		FileID: ev.FileID, FilePath: ev.FilePath, MediaID: ev.MediaID, Episode: ev.Episode, Position: -1}
}

func (m *Module) onNextEpisode(ctx context.Context, ev playback.NextEpisodeEvent) {
	if ev.NotAired {
		if _, _, err := m.service.WatchAiring(ctx, ev.ProfileID, ev.MediaID, ev.Episode-1); err != nil {
			m.log.Debug().Err(err).Msg("subtranslate: airing watch not registered")
		}
		return
	}
	if ev.InfoHash == "" || !ev.Cached {
		return
	}
	_, _ = m.service.Prefetch(ctx, contracts.FileRequest{ProfileID: ev.ProfileID, Provider: ev.Provider, InfoHash: ev.InfoHash,
		FileID: ev.FileID, FilePath: ev.FilePath, MediaID: ev.MediaID, Episode: ev.Episode})
}

// Stop implements host.Module.
func (m *Module) Stop(ctx context.Context) error {
	if m.cancel != nil {
		m.cancel()
		<-m.done
	}
	for _, u := range m.subs {
		u()
	}
	var err error
	if m.service != nil {
		err = m.service.Stop(ctx)
	}
	if m.store != nil {
		_ = m.store.Close()
	}
	return err
}

// PrepareNextEnabled is the server's "prepare the next episode" switch (on by default).
func (m *Module) PrepareNextEnabled() bool {
	m.ensure()
	if m.service == nil {
		return true
	}
	return m.service.Settings().PrepareNext
}

// Service is the module's contract for playback (nil when the database couldn't open).
func (m *Module) Service() contracts.Service {
	m.ensure()
	if m.service == nil {
		return nil
	}
	return m.service
}

// gpuTempFile is where the GPU temperature sidecar writes (SEANIME_SUBTRANSLATE_GPU_TEMP_FILE;
// default /llm-status/gpu-temp, the volume the docs' compose mounts; "off" disables it).
func gpuTempFile(getenv func(string) string) string {
	switch v := strings.TrimSpace(getenv("SEANIME_SUBTRANSLATE_GPU_TEMP_FILE")); v {
	case "":
		return "/llm-status/gpu-temp"
	case "off":
		return ""
	default:
		return v
	}
}

// envSettings applies the SEANIME_SUBTRANSLATE_* variables over the saved settings.
func envSettings(getenv func(string) string) func(application.StoredSettings) (application.StoredSettings, []string) {
	return func(s application.StoredSettings) (application.StoredSettings, []string) {
		var fixed []string
		if v := strings.TrimSpace(getenv("SEANIME_SUBTRANSLATE_ENABLED")); v != "" {
			s.Enabled = v == "1" || strings.EqualFold(v, "true")
			fixed = append(fixed, "enabled")
		}
		if v := strings.TrimSpace(getenv("SEANIME_SUBTRANSLATE_URL")); v != "" {
			s.URL = v
			fixed = append(fixed, "url")
		}
		if v := strings.TrimSpace(getenv("SEANIME_SUBTRANSLATE_API_KEY")); v != "" {
			s.APIKey = v
			fixed = append(fixed, "apiKey")
		}
		if v, err := strconv.Atoi(getenv("SEANIME_SUBTRANSLATE_RETENTION_DAYS")); err == nil {
			s.RetentionDays = v
			fixed = append(fixed, "retentionDays")
		}
		if v, err := strconv.ParseFloat(getenv("SEANIME_SUBTRANSLATE_MAX_SIZE_GB"), 64); err == nil {
			s.MaxSizeMB = int(v * 1024)
			fixed = append(fixed, "maxSizeMb")
		}
		if v, err := strconv.Atoi(getenv("SEANIME_SUBTRANSLATE_MAX_LIVE_JOBS")); err == nil {
			s.MaxLiveJobs = v
			fixed = append(fixed, "maxLiveJobs")
		}
		return s, fixed
	}
}

// readyTracker is the running "stream ready" work per device (its cancel), and the file each
// device plays now (from its last "stream ready", until it leaves the player).
type readyTracker struct {
	parent  context.Context
	mu      sync.Mutex
	running map[string]*readyToken
	playing map[string]playingFile
}

// playingFile identifies the file a device plays.
type playingFile struct{ provider, infoHash, fileID string }

func playingFileOf(ev playback.StreamEvent) playingFile {
	return playingFile{provider: ev.Provider, infoHash: ev.InfoHash, fileID: ev.FileID}
}

// setPlaying records the file the device's new stream plays.
func (w *readyTracker) setPlaying(ev playback.StreamEvent) {
	if ev.ClientID == "" {
		return
	}
	w.mu.Lock()
	w.playing[ev.ClientID] = playingFileOf(ev)
	w.mu.Unlock()
}

// isPlaying reports whether the device still plays the stream's file (a request without a
// device always passes: there is no device to point at another file).
func (w *readyTracker) isPlaying(ev playback.StreamEvent) bool {
	if ev.ClientID == "" {
		return true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	f, ok := w.playing[ev.ClientID]
	return ok && f == playingFileOf(ev)
}

type readyToken struct{ cancel context.CancelFunc }

func newReadyTracker(parent context.Context) *readyTracker {
	return &readyTracker{parent: parent, running: map[string]*readyToken{}, playing: map[string]playingFile{}}
}

// begin cancels the device's earlier work and returns the context of the new one and its end.
// A request without a device is never cancelled by another.
func (w *readyTracker) begin(clientID string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(w.parent)
	if clientID == "" {
		return ctx, cancel
	}
	tok := &readyToken{cancel: cancel}
	w.mu.Lock()
	if prev := w.running[clientID]; prev != nil {
		prev.cancel()
	}
	w.running[clientID] = tok
	w.mu.Unlock()
	return ctx, func() {
		w.mu.Lock()
		if w.running[clientID] == tok {
			delete(w.running, clientID)
		}
		w.mu.Unlock()
		cancel()
	}
}

// cancel ends the device's running work and forgets the file it played (it left the player).
func (w *readyTracker) cancel(clientID string) {
	if clientID == "" {
		return
	}
	w.mu.Lock()
	tok := w.running[clientID]
	delete(w.running, clientID)
	delete(w.playing, clientID)
	w.mu.Unlock()
	if tok != nil {
		tok.cancel()
	}
}
