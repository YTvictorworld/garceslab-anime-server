package viewersessions

import (
	"context"
	"errors"
	"sync"
	"testing"

	playback "seanime/internal/modules/playback/contracts"
	registry "seanime/internal/modules/profiles/application/sessions"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// directStreams is a debrid stream start for direct play that keeps, like the real one, one
// stream per client: a start replaces the client's stream. Each stream is named after the viewer
// session it was started for (read from the registry when the start begins). A start waits for
// its answer on the channel blockStart returned, if any.
type directStreams struct {
	playback.Streams
	reg *registry.Registry

	mu       sync.Mutex
	starts   int
	gates    map[int]chan error
	started  chan int
	current  map[string]string // client → session id of its stream
	alive    map[string]bool   // session id → its stream is still going
	observer playback.DirectStreamObserver
}

func newDirectStreams(reg *registry.Registry) *directStreams {
	return &directStreams{
		reg:     reg,
		gates:   map[int]chan error{},
		started: make(chan int, 8),
		current: map[string]string{},
		alive:   map[string]bool{},
	}
}

// blockStart makes start n (0-based) wait for the error sent on the returned channel.
func (f *directStreams) blockStart(n int) chan error {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := make(chan error)
	f.gates[n] = ch
	return ch
}

func (f *directStreams) StartStream(_ context.Context, opts *playback.StartStreamOptions) error {
	s, ok := f.reg.Get(opts.ClientId)
	f.mu.Lock()
	n := f.starts
	f.starts++
	if ok {
		if prev, had := f.current[opts.ClientId]; had {
			f.alive[prev] = false
		}
		f.current[opts.ClientId] = s.ID
		f.alive[s.ID] = true
	}
	gate := f.gates[n]
	f.mu.Unlock()
	f.started <- n
	if gate != nil {
		return <-gate
	}
	return nil
}

func (f *directStreams) cancel(clientID string, only func(owner string) bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	owner, ok := f.current[clientID]
	if !ok || (only != nil && !only(owner)) {
		return false
	}
	delete(f.current, clientID)
	f.alive[owner] = false
	return true
}

func (f *directStreams) CancelDirectStream(clientID string, _ *playback.CancelStreamOptions) bool {
	return f.cancel(clientID, nil)
}

func (f *directStreams) CancelDirectStreamOf(clientID, sessionID string, _ *playback.CancelStreamOptions) bool {
	return f.cancel(clientID, func(owner string) bool { return owner == sessionID })
}

func (f *directStreams) CancelStreamFor(clientID string, opts *playback.CancelStreamOptions) {
	f.CancelDirectStream(clientID, opts)
}

func (f *directStreams) SetDirectStreamObserver(o playback.DirectStreamObserver) {
	f.mu.Lock()
	f.observer = o
	f.mu.Unlock()
}

func (f *directStreams) observe(client string, info playback.DirectStreamInfo, ev playback.DirectStreamEvent) {
	f.mu.Lock()
	o := f.observer
	f.mu.Unlock()
	o(client, info, ev)
}

func (f *directStreams) isAlive(sessionID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.alive[sessionID]
}

func newDirectStartEnv(t *testing.T) (*Service, *registry.Registry, *directStreams) {
	t.Helper()
	logger := zerolog.Nop()
	reg := registry.New(registry.Options{Max: 3})
	streams := newDirectStreams(reg)
	svc := New(Ports{
		Viewers: func() sessions.Registry { return reg },
		Lane:    func() profiles.PlaybackLane { return fakeLane{} },
		Streams: func() playback.Streams { return streams },
		Logger:  &logger,
	})
	svc.Install()
	t.Cleanup(svc.Close)
	return svc, reg, streams
}

func startDirectEpisode(svc *Service, client string) error {
	ctx := profiles.WithProfile(context.Background(), &profiles.Profile{ID: 1, Name: "Ana"})
	return svc.Start(ctx, &playback.StartStreamOptions{ClientId: client, MediaId: 10, EpisodeNumber: 1, PlaybackType: playback.PlaybackTypeExternalPlayer}, "LG TV")
}

// #256: on the same TV and the same episode, start A waits inside the stream start while start B
// succeeds; then A fails. B's session and B's stream stay: A's failure only ends what A took.
func TestFailedOlderDirectStartKeepsTheNewerStart(t *testing.T) {
	svc, reg, streams := newDirectStartEnv(t)
	answerA := streams.blockStart(0)

	doneA := make(chan error, 1)
	go func() { doneA <- startDirectEpisode(svc, "tv-a") }()
	require.Equal(t, 0, <-streams.started, "A is inside the stream start")

	require.NoError(t, startDirectEpisode(svc, "tv-a"), "B succeeds")
	require.Equal(t, 1, <-streams.started)
	b, ok := reg.Get("tv-a")
	require.True(t, ok)
	require.True(t, streams.isAlive(b.ID))

	answerA <- errors.New("fake: A's release is gone")
	require.Error(t, <-doneA)

	got, ok := reg.Get("tv-a")
	require.True(t, ok, "B's session is still there")
	require.Equal(t, b.ID, got.ID)
	require.Equal(t, 1, reg.Count())
	require.True(t, streams.isAlive(b.ID), "B's stream is not cancelled")
}

// The plain case still works: a single direct start that fails frees its session and stops its
// own stream.
func TestFailedDirectStartFreesItsSession(t *testing.T) {
	svc, reg, streams := newDirectStartEnv(t)
	answer := streams.blockStart(0)
	done := make(chan error, 1)
	go func() { done <- startDirectEpisode(svc, "tv-a") }()
	require.Equal(t, 0, <-streams.started)
	s, ok := reg.Get("tv-a")
	require.True(t, ok)
	require.True(t, streams.isAlive(s.ID))

	answer <- errors.New("fake: no release")
	require.Error(t, <-done)
	_, ok = reg.Get("tv-a")
	require.False(t, ok, "the failed start's session is gone")
	require.Zero(t, reg.Count())
	require.False(t, streams.isAlive(s.ID), "its own stream is stopped")
}

// #256: a late "failed" of the older stream (named after its session) ends only that session; the
// newer start's session of the same episode stays until its own stream fails.
func TestLateFailureOfAnOlderDirectStreamKeepsTheNewerSession(t *testing.T) {
	_, reg, streams := newDirectStartEnv(t)
	a, err := reg.Acquire(sessions.AcquireRequest{ClientID: "tv-a", ProfileID: 1, MediaID: 10, Episode: 1})
	require.NoError(t, err)
	b, err := reg.Acquire(sessions.AcquireRequest{ClientID: "tv-a", ProfileID: 1, MediaID: 10, Episode: 1})
	require.NoError(t, err)

	streams.observe("tv-a", playback.DirectStreamInfo{MediaId: 10, EpisodeNumber: 1, SessionId: a.ID}, playback.DirectStreamFailed)
	got, ok := reg.Get("tv-a")
	require.True(t, ok)
	require.Equal(t, b.ID, got.ID)

	streams.observe("tv-a", playback.DirectStreamInfo{MediaId: 10, EpisodeNumber: 1, SessionId: b.ID}, playback.DirectStreamFailed)
	require.Zero(t, reg.Count(), "its own stream's failure ends it")
}
