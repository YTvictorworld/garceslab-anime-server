package core

import (
	"seanime/internal/modules/playback/application/debridstream"
	playback "seanime/internal/modules/playback/contracts"
	viewersessions "seanime/internal/modules/profiles/application/sessions"
	"seanime/internal/modules/profiles/contracts/sessions"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// fakeDirectStreams records the direct debrid streams the viewer sessions cancel.
type fakeDirectStreams struct {
	mu        sync.Mutex
	cancelled []string
}

func (f *fakeDirectStreams) CancelDirectStream(clientID string, opts *playback.CancelStreamOptions) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if opts == nil || opts.RemoveTorrent {
		f.cancelled = append(f.cancelled, "bad options for "+clientID)
		return true
	}
	f.cancelled = append(f.cancelled, clientID)
	return true
}

func (f *fakeDirectStreams) all() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.cancelled...)
}

// Ending a viewer session (Settings → Stop: ReleaseByID) or deleting its profile (ForgetProfile)
// cancels the client's pending debrid resolve, and keeps the torrent on the debrid service.
// The registry is the profiles module's; OnRelease is the one installViewerSessions sets.
func TestEndingAViewerSessionCancelsItsDebridResolve(t *testing.T) {
	logger := zerolog.Nop()
	streams := &fakeDirectStreams{}
	reg := viewersessions.New(viewersessions.Options{Max: 3})
	reg.SetOnRelease(onViewerSessionEnded(func() directStreamCanceller { return streams }, &logger))

	tv, err := reg.Acquire(sessions.AcquireRequest{ClientID: "tv-a", ProfileID: 1, MediaID: 10, Episode: 1})
	require.NoError(t, err)
	_, err = reg.Acquire(sessions.AcquireRequest{ClientID: "tv-b", ProfileID: 2, MediaID: 20, Episode: 1})
	require.NoError(t, err)
	_, err = reg.Acquire(sessions.AcquireRequest{ClientID: "tv-c", ProfileID: 3, MediaID: 30, Episode: 1})
	require.NoError(t, err)

	_, err = reg.ReleaseByID(tv.ID, sessions.ReasonAdmin)
	require.NoError(t, err)
	require.Equal(t, []string{"tv-a"}, streams.all(), "Stop cancels only that client's resolve")

	reg.ForgetProfile(2)
	require.Equal(t, []string{"tv-a", "tv-b"}, streams.all(), "deleting the profile cancels its client's resolve")
	require.Equal(t, 1, reg.Count())
}

// Without a debrid client the session still ends (nothing to cancel), and directStreams never
// hands back a nil debrid client inside the interface.
func TestEndingAViewerSessionWithoutDebridClient(t *testing.T) {
	logger := zerolog.Nop()
	app := &App{Logger: &logger}
	require.Nil(t, app.directStreams())

	reg := viewersessions.New(viewersessions.Options{Max: 3})
	reg.SetOnRelease(onViewerSessionEnded(app.directStreams, app.Logger))
	s, err := reg.Acquire(sessions.AcquireRequest{ClientID: "tv-a", ProfileID: 1, MediaID: 10, Episode: 1})
	require.NoError(t, err)
	_, err = reg.ReleaseByID(s.ID, sessions.ReasonAdmin)
	require.NoError(t, err)
	require.Zero(t, reg.Count())

	app.DebridClientRepository = &debridstream.Repository{}
	require.NotNil(t, app.directStreams())
}
