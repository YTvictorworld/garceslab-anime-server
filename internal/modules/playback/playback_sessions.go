package playback

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"

	"seanime/internal/modules/playback/application/debridstream"
	"seanime/internal/modules/playback/application/playbacksession"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/modules/playback/infrastructure/budget"
	"seanime/internal/modules/playback/infrastructure/loopback"
	"seanime/internal/modules/playback/infrastructure/playbacksessions"
	"seanime/internal/modules/playback/infrastructure/playtoken"
	"seanime/internal/modules/playback/infrastructure/transcoder/cassette"
	"seanime/internal/modules/playback/webapi"
	"seanime/internal/player"
	"seanime/internal/util"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// The browsers' playback sessions (#100, step 10): the use case with its adapters, the loopback
// source (made on first use), its own converter, the side channel sending to the native player,
// and the player's events: a seek moves the side channel, the player's end ends the session.

type playbackSessions struct {
	svc *playbacksession.Service

	// The conversion budget (#100, step 12): the GPU's self-check, the owner's limit, the heat
	// (the server's shared thermometer, given by SetPorts) and the video memory.
	budget      *budget.Budget
	check       *budget.SelfCheck
	thermometer atomic.Pointer[budget.Thermometer]
	runMu       sync.Mutex
	runCtx      context.Context
	runCancel   context.CancelFunc
	runDone     chan struct{}

	lbMu sync.Mutex
	lb   *loopback.Server

	sub  player.Subscriber
	done chan struct{}
}

func newPlaybackSessions(m *Module, deps Deps) (*playbackSessions, error) {
	tokens, err := playtoken.New()
	if err != nil {
		return nil, err
	}
	ps := &playbackSessions{}
	logger := deps.Logger
	if logger == nil {
		logger = new(zerolog.Nop())
	}
	encoder := cassette.EncoderFromEnv(deps.Getenv)
	ps.check = &budget.SelfCheck{
		Encoder: encoder.Name(),
		Ffmpeg: func() string {
			if s := m.transcoder.CurrentSettings(); s != nil {
				return s.FfmpegPath
			}
			return ""
		},
		Logger: logger,
	}
	cfg := budget.Config{
		Limits: func() budget.Limits { return budget.LimitsFrom(m.transcoder.CurrentSettings()) },
		Thermometer: func() budget.Thermometer {
			if t := ps.thermometer.Load(); t != nil {
				return *t
			}
			return nil
		},
		Status: ps.check.Status,
		Logger: logger,
	}
	var beforeProcess func(context.Context) error
	if encoder.Name() == "nvenc" {
		cfg.FreeMemoryMiB = budget.FreeMemory(nil)
	}
	ps.budget = budget.New(cfg)
	if encoder.Name() == "nvenc" {
		beforeProcess = ps.budget.BeforeProcess
	}
	// The self-check runs again whenever the settings are saved (the conversion setting changed).
	m.transcoder.SetOnSettingsChanged(ps.recheck)
	ps.svc = playbacksession.New(playbacksession.Options{
		Sources: &playbacksessions.Sources{Loopback: ps.loopback(logger, m.transcoder.PlaybackSourcesDir), Logger: logger},
		Transcoder: &playbacksessions.Transcoder{Cassette: m.transcoder.PlaybackCassette,
			Encoder: encoder, BeforeProcess: beforeProcess},
		Budget:    ps.budget,
		Subtitles: &playbacksessions.Subtitles{Sink: m.nativePlayer, Logger: logger},
		Tokens:    tokens,
		Logger:    &playbacksessions.Logger{Log: logger},
	})
	ps.sub = m.coordinator.Subscribe("playbacksessions")
	ps.done = make(chan struct{})
	go ps.listen()
	return ps, nil
}

// loopback makes the loopback source on first use, with its file cache in the transcode folder
// (cacheDir, read then: the folder is known once the transcoder is initialised).
func (ps *playbackSessions) loopback(logger *zerolog.Logger, cacheDir func() string) func() (*loopback.Server, error) {
	return func() (*loopback.Server, error) {
		ps.lbMu.Lock()
		defer ps.lbMu.Unlock()
		if ps.lb != nil {
			return ps.lb, nil
		}
		lb, err := loopback.New(logger, loopback.Options{CacheDir: cacheDir()})
		if err != nil {
			return nil, err
		}
		ps.lb = lb
		return lb, nil
	}
}

// listen routes the player's events of a playback session: its seeks to the side channel, its
// end to the session's end.
func (ps *playbackSessions) listen() {
	defer close(ps.done)
	for ev := range ps.sub.Events() {
		func() {
			defer util.RecoverInModule("playbacksessions/listen")
			key := ev.GetSessionKey()
			if key.PlaybackID == "" || !ps.svc.Has(key.ClientID, key.PlaybackID) {
				return
			}
			switch e := ev.(type) {
			case *player.SeekedEvent:
				ps.svc.Seek(key.ClientID, key.PlaybackID, e.CurrentTime)
			case *player.TerminatedEvent:
				_ = ps.svc.Delete(key.PlaybackID, key.ClientID)
			}
		}()
	}
}

// start runs the self-check and then the budget's heat loop until stop.
func (ps *playbackSessions) start() {
	ps.runMu.Lock()
	defer ps.runMu.Unlock()
	if ps.runCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ps.runCtx, ps.runCancel, ps.runDone = ctx, cancel, make(chan struct{})
	done := ps.runDone
	go func() {
		defer close(done)
		defer util.RecoverInModule("playbacksessions/budget")
		ps.check.Check(ctx)
		ps.budget.Run(ctx)
	}()
}

// recheck runs the self-check again in the background (the settings changed).
func (ps *playbackSessions) recheck() {
	ps.runMu.Lock()
	ctx := ps.runCtx
	ps.runMu.Unlock()
	if ctx == nil {
		return // not started: the start runs it
	}
	go func() {
		defer util.RecoverInModule("playbacksessions/recheck")
		ps.check.Check(ctx)
	}()
}

func (ps *playbackSessions) stop() {
	ps.runMu.Lock()
	cancel, done := ps.runCancel, ps.runDone
	ps.runCancel, ps.runCtx, ps.runDone = nil, nil, nil
	ps.runMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// ConversionStatus is what the admin settings show about video conversion.
func (ps *playbackSessions) conversionStatus(m *Module) webapi.ConversionStatus {
	st := ps.check.Status()
	lim := budget.LimitsFrom(m.transcoder.CurrentSettings())
	hot, cpu, gpu := ps.budget.Hot()
	out := webapi.ConversionStatus{
		Ready: st.Ready, Message: st.Message(), Encoder: st.Encoder, GPU: st.GPU, Driver: st.Driver,
		MaxSimultaneousConversions: lim.MaxConversions, Running: ps.budget.Running(), TooHot: hot,
		Guide: conversionGuide,
	}
	out.CPUTemperature, out.CPUTemperatureKnown = cpu.C, cpu.OK
	out.GPUTemperature, out.GPUTemperatureKnown = gpu.C, gpu.OK
	return out
}

// conversionGuide is the hint next to the limit (plan §4.4), from the test server's RTX 3050
// Laptop (4 GB, driver 595.71.05). Video memory: with the translation model loaded about 800 MiB
// are free; a conversion took about 290 MiB when the card also decodes the file (-hwaccel cuda,
// plan §4.6) and about 140 MiB when it only encodes (TestNVENCSessionLimit: a test pattern
// uploaded from the CPU, as a Hi10p file is), and each GPU ffmpeg needs 400 MiB free to start, so
// about 2 at once. The driver's cap: with the model unloaded TestNVENCSessionLimit ran 12
// sessions, and the 13th failed with "incompatible client key" while 2077 MiB were still free.
const conversionGuide = "With subtitle translation running, the graphics card's memory allows about 2 conversions at once (each took 150 to 300 MB in tests, more when the card also decodes the video). The driver also caps how many videos its encoder converts at once (12 on the test server's card), so raise this only after checking."

func (ps *playbackSessions) close(coordinator interface{ Unsubscribe(string) }) {
	ps.stop()
	ps.svc.Close()
	if coordinator != nil {
		coordinator.Unsubscribe("playbacksessions")
		<-ps.done
	}
	ps.lbMu.Lock()
	lb := ps.lb
	ps.lb = nil
	ps.lbMu.Unlock()
	if lb != nil {
		_ = lb.Close()
	}
}

// browserSessions adapts the use case to the stream start's port.
type browserSessions struct{ svc *playbacksession.Service }

func (b browserSessions) Choose(ctx context.Context, c debridstream.BrowserChoice) (debridstream.BrowserChosen, error) {
	choice, err := b.svc.Choose(ctx, chooseRequestOf(c))
	if err != nil {
		return debridstream.BrowserChosen{}, err
	}
	out := debridstream.BrowserChosen{Direct: choice.Session == nil, Metadata: choice.Metadata}
	if len(choice.Decision.Reasons) > 0 {
		out.Reason = choice.Decision.Reasons[0]
	}
	if choice.Session != nil {
		out.SessionID, out.PlayURL = choice.Session.SessionID, choice.Session.PlayURL
	}
	return out, nil
}

// chooseRequestOf is the use case's request for a stream start's choice.
func chooseRequestOf(c debridstream.BrowserChoice) playbacksession.ChooseRequest {
	return playbacksession.ChooseRequest{
		ClientID: c.ClientID, ViewerSessionID: c.ViewerSessionID, Link: c.Link, Profile: c.Profile,
		Quality: c.Quality, Network: domain.ParseNetwork(c.Network), AllowDirect: c.AllowDirect, AudioTrack: c.AudioTrack,
		QualityByNetwork: c.QualityByNetwork, File: c.File, OriginalStalled: c.OriginalStalled,
		OnQueue: c.OnQueue,
	}
}

func (b browserSessions) End(sessionID, clientID string) { _ = b.svc.Delete(sessionID, clientID) }

// PlaybackLinkAllowed reports whether a request is a playback session's playlist or segment with
// its valid token, for its viewer: the server's password check lets it through (a video element
// sends no API header). Anything else gets the password check as usual.
func (m *Module) PlaybackLinkAllowed(c echo.Context) bool {
	if m.playback == nil || c == nil || m.clientID == nil {
		return false
	}
	path := c.Request().URL.Path
	rest, ok := strings.CutPrefix(path, playbacksession.HLSPrefix)
	if !ok {
		return false
	}
	id, _, ok := strings.Cut(rest, "/")
	if !ok || id == "" {
		return false
	}
	return m.playback.svc.Authorized(id, m.clientID(c), c.QueryParam("token"), path)
}
