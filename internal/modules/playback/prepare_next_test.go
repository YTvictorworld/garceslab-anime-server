package playback

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	library "seanime/internal/modules/library/contracts"
	"seanime/internal/modules/playback/application/preparenext"
	"seanime/internal/shared/eventbus"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrepareNextSwitch(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == PrepareNextEnvVar {
				return v
			}
			return ""
		}
	}
	assert.False(t, prepareNextDisabled(env("")), "on by default")
	assert.False(t, prepareNextDisabled(env("1")))
	assert.True(t, prepareNextDisabled(env("0")))
	assert.True(t, prepareNextDisabled(env("false")))
	assert.True(t, prepareNextDisabled(env(" OFF ")))
}

type countingFinder struct{ calls atomic.Int32 }

func (f *countingFinder) PickRelease(context.Context, int, int) (preparenext.Pick, error) {
	f.calls.Add(1)
	return preparenext.Pick{}, nil
}

// The module hears the episode progress on the bus from Start to Stop.
func TestModuleListensToTheEpisodeProgress(t *testing.T) {
	bus := eventbus.New(zerolog.Nop())
	t.Cleanup(bus.Close)
	finder := &countingFinder{}
	m := &Module{deps: Deps{Bus: bus}, prepareNext: preparenext.New(preparenext.Deps{Finder: finder})}
	require.NoError(t, m.Start(context.Background()))
	topic := eventbus.NewTopic[library.EpisodeProgressEvent](library.EpisodeProgressTopic)
	eventbus.Publish(bus, topic, library.EpisodeProgressEvent{ProfileID: 1, MediaID: 7, Episode: 3, Position: 800, Duration: 1400})
	deadline := time.Now().Add(5 * time.Second)
	for finder.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	assert.Equal(t, int32(1), finder.calls.Load())
	require.NoError(t, m.Stop(context.Background()))
	eventbus.Publish(bus, topic, library.EpisodeProgressEvent{ProfileID: 2, MediaID: 7, Episode: 3, Position: 800, Duration: 1400})
	assert.Equal(t, int32(1), finder.calls.Load(), "nothing after Stop")
}

func TestPrepareAdaptersRefuseForeignReleases(t *testing.T) {
	assert.Error(t, prepareAdder{}.AddRelease(context.Background(), preparenext.Pick{Release: "x"}))
	svc := preparenext.New(preparenext.Deps{})
	defer svc.Close()
	_, ok := preparedReleases{svc: svc}.TakeRelease(context.Background(), 1, 2)
	assert.False(t, ok)
	assert.True(t, prepareSettings{m: &Module{}}.Enabled(context.Background(), 1), "no port: on")
}
