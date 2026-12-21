package viewersessions

import (
	"sync"
	"testing"

	playback "seanime/internal/modules/playback/contracts"
	registry "seanime/internal/modules/profiles/application/sessions"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (subtitle translation): a viewer session that ends tells OnStopped which device
// of which profile stopped watching, after its debrid resolve was cancelled as before.
func TestEndingAViewerSessionTellsOnStopped(t *testing.T) {
	logger := zerolog.Nop()
	reg := registry.New(registry.Options{Max: 3})
	streams := newDirectStreams(reg)
	type stop struct {
		client  string
		profile int64
	}
	var mu sync.Mutex
	var stops []stop
	svc := New(Ports{
		Viewers: func() sessions.Registry { return reg },
		Lane:    func() profiles.PlaybackLane { return fakeLane{} },
		Streams: func() playback.Streams { return streams },
		Logger:  &logger,
		OnStopped: func(clientID string, profileID int64) {
			mu.Lock()
			stops = append(stops, stop{clientID, profileID})
			mu.Unlock()
		},
	})
	svc.Install()
	t.Cleanup(svc.Close)

	tv, err := reg.Acquire(sessions.AcquireRequest{ClientID: "tv-a", ProfileID: 4, MediaID: 10, Episode: 1})
	require.NoError(t, err)
	_, err = reg.ReleaseByID(tv.ID, sessions.ReasonStopped)
	require.NoError(t, err)

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []stop{{"tv-a", 4}}, stops)
}
