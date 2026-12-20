package viewersessions

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	playback "seanime/internal/modules/playback/contracts"
	registry "seanime/internal/modules/profiles/application/sessions"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// runRecorder is the registry with its periodic checks (Run) recorded.
type runRecorder struct {
	*registry.Registry
	runs     atomic.Int32
	started  chan struct{}
	returned atomic.Bool
}

func (r *runRecorder) Run(ctx context.Context, interval time.Duration) {
	if r.runs.Add(1) == 1 {
		close(r.started)
	}
	r.Registry.Run(ctx, interval)
	r.returned.Store(true)
}

// The registry's idle and disconnect checks Install starts used to run on a background context
// nothing cancelled, so every viewer sessions service left one running forever (also after the
// server stopped, and one more per test). Close stops them and returns once they have ended;
// Install doesn't start them again afterwards.
func TestCloseStopsTheRegistryChecks(t *testing.T) {
	logger := zerolog.Nop()
	reg := &runRecorder{Registry: registry.New(registry.Options{Max: 3}), started: make(chan struct{})}
	svc := New(Ports{
		Viewers: func() sessions.Registry { return reg },
		Lane:    func() profiles.PlaybackLane { return fakeLane{} },
		Streams: func() playback.Streams { return nil },
		Logger:  &logger,
	})
	svc.Install()
	svc.Install() // installed again (the profiles runtime reinstalled): still one check loop
	select {
	case <-reg.started:
	case <-time.After(10 * time.Second):
		t.Fatal("Install didn't start the registry checks")
	}

	svc.Close()
	require.True(t, reg.returned.Load(), "Close returned before the checks ended")
	svc.Close() // again: nothing to do

	svc.Install()
	require.EqualValues(t, 1, reg.runs.Load(), "the checks never start again after Close")

	// A service that never started them closes at once.
	New(Ports{}).Close()
}
