package viewersessions

import (
	playback "seanime/internal/modules/playback/contracts"
	registry "seanime/internal/modules/profiles/application/sessions"
	profiles "seanime/internal/modules/profiles/contracts"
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

func (f *fakeDirectStreams) CancelDirectStreamOf(clientID, _ string, opts *playback.CancelStreamOptions) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if opts == nil || opts.RemoveTorrent {
		f.cancelled = append(f.cancelled, "bad options for "+clientID)
		return true
	}
	if opts.NotifyStartStopped {
		clientID += " (told)"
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
// The registry is the profiles module's; OnRelease is the one Install sets.
func TestEndingAViewerSessionCancelsItsDebridResolve(t *testing.T) {
	logger := zerolog.Nop()
	streams := &fakeDirectStreams{}
	reg := registry.New(registry.Options{Max: 3})
	reg.SetOnRelease(OnSessionEnded(func() StreamCanceller { return streams }, &logger))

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

// Without a debrid stream start the session still ends (nothing to cancel), and Install's
// OnRelease never hands back a nil stream start inside the interface.
func TestEndingAViewerSessionWithoutDebridClient(t *testing.T) {
	logger := zerolog.Nop()
	reg := registry.New(registry.Options{Max: 3})
	var streams playback.Streams // none (a nil interface)
	svc := New(Ports{
		Viewers: func() sessions.Registry { return reg },
		Lane:    func() profiles.PlaybackLane { return fakeLane{} },
		Streams: func() playback.Streams { return streams },
		Logger:  &logger,
	})
	svc.Install()
	t.Cleanup(svc.Close)
	s, err := reg.Acquire(sessions.AcquireRequest{ClientID: "tv-a", ProfileID: 1, MediaID: 10, Episode: 1})
	require.NoError(t, err)
	_, err = reg.ReleaseByID(s.ID, sessions.ReasonAdmin)
	require.NoError(t, err)
	require.Zero(t, reg.Count())
}

// fakeLane is a relayed playback lane nobody holds.
type fakeLane struct{ profiles.PlaybackLane }

func (fakeLane) ActiveOwner() (*profiles.Profile, bool)                           { return nil, false }
func (fakeLane) SetCapacityFunc(func(p *profiles.Profile, clientID string) error) {}

// #376 review: a session the device stopped itself ("stopped": no viewer-session-ended event)
// asks the stream to tell the device about a start it stops; the other reasons, which send that
// event, don't.
func TestAStoppedSessionAsksItsStartToBeTold(t *testing.T) {
	logger := zerolog.Nop()
	streams := &fakeDirectStreams{}
	reg := registry.New(registry.Options{Max: 3})
	reg.SetOnRelease(OnSessionEnded(func() StreamCanceller { return streams }, &logger))
	_, err := reg.Acquire(sessions.AcquireRequest{ClientID: "tv-a", ProfileID: 1, MediaID: 10, Episode: 1})
	require.NoError(t, err)
	tvB, err := reg.Acquire(sessions.AcquireRequest{ClientID: "tv-b", ProfileID: 2, MediaID: 20, Episode: 1})
	require.NoError(t, err)
	require.True(t, reg.Release("tv-a", 0, 0, sessions.ReasonStopped))
	_, err = reg.ReleaseByID(tvB.ID, sessions.ReasonAdmin)
	require.NoError(t, err)
	require.Equal(t, []string{"tv-a (told)", "tv-b"}, streams.all())
}
