package viewersessions

import (
	"context"
	"sync"
	"testing"
	"time"

	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"

	"github.com/stretchr/testify/require"
)

// A browser's start (#100) takes one of the three viewer sessions, not the single relayed lane:
// its repackaged stream is its own session on the server's converter. A fourth device gets
// LANES_FULL, as for direct play, and two browsers can start at once.
func TestBrowserStartTakesAViewerSession(t *testing.T) {
	e := newFailedStartEnv(t) // tv-a and tv-b already hold sessions
	browser := func(ctx context.Context, client string) error {
		return e.svc.Start(ctx, &playback.StartStreamOptions{ClientId: client, MediaId: 30, EpisodeNumber: 1, PlaybackType: playback.PlaybackTypeBrowser}, "Browser")
	}
	require.NoError(t, browser(e.carl, "laptop"))
	require.False(t, e.laneBusy(), "the relayed lane stays free")
	_, ok := e.reg.Get("laptop")
	require.True(t, ok, "the browser holds a viewer session")

	err := browser(e.dana, "phone") // another profile: a fourth session
	var slotErr *SlotError
	require.ErrorAs(t, err, &slotErr)
	require.ErrorIs(t, err, sessions.ErrLanesFull)

	e.reg.Release("tv-a", 0, 0, sessions.ReasonStopped)
	require.NoError(t, browser(e.dana, "phone"), "a second browser at the same time")
	require.True(t, playback.PlaybackTypeBrowser.TakesViewerSession())
	require.False(t, playback.PlaybackTypeBrowser.IsDirect(), "the server relays it: never treated as a link the client plays itself")
	require.False(t, playback.PlaybackTypeNativePlayer.TakesViewerSession())
}

// A browser playing directly takes the relay's lane through its start's claim: another device's
// start through the relay is then refused (PLAYBACK_BUSY) instead of replacing its stream, and a
// second browser can't claim it too. Releasing the claim frees the lane.
func TestBrowserDirectPlayClaimsTheRelayLane(t *testing.T) {
	e := newFailedStartEnv(t)
	e.reg.Release("tv-a", 0, 0, sessions.ReasonStopped)
	e.reg.Release("tv-b", 0, 0, sessions.ReasonStopped)
	require.NoError(t, e.svc.Start(e.carl, &playback.StartStreamOptions{ClientId: "laptop", MediaId: 30, EpisodeNumber: 1, PlaybackType: playback.PlaybackTypeBrowser}, "Browser"))
	require.NoError(t, e.svc.Start(e.dana, &playback.StartStreamOptions{ClientId: "phone", MediaId: 31, EpisodeNumber: 1, PlaybackType: playback.PlaybackTypeBrowser}, "Browser"))
	e.streams.mu.Lock()
	claims := append([]func() (func(), error){}, e.streams.claims...)
	e.streams.mu.Unlock()
	require.Len(t, claims, 2)
	require.NotNil(t, claims[0], "a browser's start can claim the relay")

	release, err := claims[0]()
	require.NoError(t, err)
	require.True(t, e.laneBusy())
	_, err = claims[1]()
	require.ErrorIs(t, err, profiles.ErrPlaybackBusy, "a second browser can't play directly at the same time")

	err = e.svc.Start(profiles.WithProfile(context.Background(), &profiles.Profile{ID: 5, Name: "Eve"}),
		&playback.StartStreamOptions{ClientId: "tv-e", MediaId: 32, EpisodeNumber: 1, PlaybackType: playback.PlaybackTypeNativePlayer}, "TV")
	require.ErrorIs(t, err, profiles.ErrPlaybackBusy, "the TV's relayed start doesn't replace the browser's stream")
	_, ok := e.reg.Get("laptop")
	require.True(t, ok, "the browser keeps its viewer session")

	release()
	require.False(t, e.laneBusy())
}

// One profile on two devices takes two slots: Ana's laptop watches a repackaged stream (a viewer
// session) and Ana's TV starts through the relay (the lane). Bob gets the last slot and Carl gets
// LANES_FULL: three streams, never four. The relayed lane counts once with a viewer session only
// when the very client holding that session took it for a browser's direct play.
func TestSameProfileOnTwoDevicesTakesTwoSlots(t *testing.T) {
	e := newFailedStartEnv(t)
	e.reg.Release("tv-a", 0, 0, sessions.ReasonStopped)
	e.reg.Release("tv-b", 0, 0, sessions.ReasonStopped)
	ana := profiles.WithProfile(context.Background(), &profiles.Profile{ID: 7, Name: "Ana"})

	require.NoError(t, e.svc.Start(ana, &playback.StartStreamOptions{ClientId: "ana-laptop", MediaId: 30, EpisodeNumber: 1, PlaybackType: playback.PlaybackTypeBrowser}, "Browser"))
	require.NoError(t, e.svc.Start(ana, &playback.StartStreamOptions{ClientId: "ana-tv", MediaId: 31, EpisodeNumber: 1, PlaybackType: playback.PlaybackTypeNativePlayer}, "TV"))
	_, err := e.reg.Acquire(sessions.AcquireRequest{ClientID: "bob-tv", ProfileID: 8, ProfileName: "Bob", MediaID: 40, Episode: 1})
	require.NoError(t, err)
	_, err = e.reg.Acquire(sessions.AcquireRequest{ClientID: "carl-tv", ProfileID: 9, ProfileName: "Carl", MediaID: 41, Episode: 1})
	require.ErrorIs(t, err, sessions.ErrLanesFull, "a fourth stream")
}

// A browser playing directly holds its viewer session and the lane: one device, one slot, so
// two more devices still get theirs.
func TestBrowserDirectPlayIsOneSlot(t *testing.T) {
	e := newFailedStartEnv(t)
	e.reg.Release("tv-a", 0, 0, sessions.ReasonStopped)
	e.reg.Release("tv-b", 0, 0, sessions.ReasonStopped)
	require.NoError(t, e.svc.Start(e.carl, &playback.StartStreamOptions{ClientId: "laptop", MediaId: 30, EpisodeNumber: 1, PlaybackType: playback.PlaybackTypeBrowser}, "Browser"))
	e.streams.mu.Lock()
	claim := e.streams.claims[len(e.streams.claims)-1]
	e.streams.mu.Unlock()
	release, err := claim()
	require.NoError(t, err)
	_, err = e.reg.Acquire(sessions.AcquireRequest{ClientID: "tv-x", ProfileID: 21, ProfileName: "X", MediaID: 40, Episode: 1})
	require.NoError(t, err)
	_, err = e.reg.Acquire(sessions.AcquireRequest{ClientID: "tv-y", ProfileID: 22, ProfileName: "Y", MediaID: 41, Episode: 1})
	require.NoError(t, err, "the browser's lane and session are one slot")
	_, err = e.reg.Acquire(sessions.AcquireRequest{ClientID: "tv-z", ProfileID: 23, ProfileName: "Z", MediaID: 42, Episode: 1})
	require.ErrorIs(t, err, sessions.ErrLanesFull)
	release()
}

// Test-server run (#100): after the browser had gone and the owner stopped its session in
// Settings, the relayed lane stayed "relayed: <profile>" (the browser's player kept its session on
// the media core) and went on taking a slot. A session stopped in Settings, replaced by another
// device, or expired because the browser is gone (disconnected for 45 s, idle: a closed tab sends
// nothing) now ends that episode's relayed playback, and the lane is freed once the media core
// lets go of it (asynchronously, as in production). The device starting another episode itself
// keeps it.
func TestEndedSessionFreesItsRelayClaim(t *testing.T) {
	e := newFailedStartEnv(t)
	e.reg.Release("tv-a", 0, 0, sessions.ReasonStopped)
	e.reg.Release("tv-b", 0, 0, sessions.ReasonStopped)
	var mu sync.Mutex
	relaying := map[string]bool{}
	type end struct {
		client    string
		media, ep int
	}
	var ended []end
	e.lane.SetActiveFunc(func() bool { mu.Lock(); defer mu.Unlock(); return len(relaying) > 0 })
	e.svc.ports.EndRelayed = func(client string, media, ep int) {
		mu.Lock()
		ended = append(ended, end{client, media, ep})
		mu.Unlock()
		go func() { // the media core's terminated event comes later
			time.Sleep(30 * time.Millisecond)
			mu.Lock()
			delete(relaying, client)
			mu.Unlock()
		}()
	}
	start := func(client string, ep int) {
		require.NoError(t, e.svc.Start(e.carl, &playback.StartStreamOptions{ClientId: client, MediaId: 30, EpisodeNumber: ep, PlaybackType: playback.PlaybackTypeBrowser}, "Browser"))
		e.streams.mu.Lock()
		claim := e.streams.claims[len(e.streams.claims)-1]
		e.streams.mu.Unlock()
		_, err := claim()
		require.NoError(t, err)
		mu.Lock()
		relaying[client] = true
		mu.Unlock()
	}
	endedNow := func() []end { mu.Lock(); defer mu.Unlock(); return append([]end(nil), ended...) }

	start("laptop", 1)
	require.True(t, e.laneBusy())
	start("laptop", 2) // the same device, another episode
	require.Empty(t, endedNow(), "a new start of the same client doesn't end its relay")

	for i, reason := range []sessions.Reason{sessions.ReasonDisconnected, sessions.ReasonIdle, sessions.ReasonAdmin} {
		_, err := e.reg.ReleaseByID(mustSession(t, e, "laptop"), reason)
		require.NoError(t, err)
		require.Len(t, endedNow(), i+1, "%s ends the relayed playback", reason)
		require.Equal(t, end{"laptop", 30, 2}, endedNow()[i], "that episode's")
		require.Eventually(t, func() bool { return !e.laneBusy() }, 2*time.Second, 5*time.Millisecond, "%s: then the lane is free", reason)
		start("laptop", 2)
	}

	// Another client's session ending doesn't touch the claim.
	_, err := e.reg.Acquire(sessions.AcquireRequest{ClientID: "tv-x", ProfileID: 9, MediaID: 1, Episode: 1})
	require.NoError(t, err)
	e.reg.Release("tv-x", 0, 0, sessions.ReasonAdmin)
	require.True(t, e.laneBusy())
}

// Third review of #376: the same profile starting on its TV through the relay renews the lane
// the laptop's browser claimed; when the laptop's session then ends (replaced), the wait for the
// media core must not free the lane the TV's start now holds (still being prepared: nothing
// plays yet).
func TestEndedClaimNeverFreesALaneTakenSince(t *testing.T) {
	e := newFailedStartEnv(t)
	e.reg.Release("tv-a", 0, 0, sessions.ReasonStopped)
	e.reg.Release("tv-b", 0, 0, sessions.ReasonStopped)
	e.svc.ports.EndRelayed = func(string, int, int) {}
	require.NoError(t, e.svc.Start(e.carl, &playback.StartStreamOptions{ClientId: "laptop", MediaId: 30, EpisodeNumber: 1, PlaybackType: playback.PlaybackTypeBrowser}, "Browser"))
	e.streams.mu.Lock()
	claim := e.streams.claims[len(e.streams.claims)-1]
	e.streams.mu.Unlock()
	_, err := claim()
	require.NoError(t, err)

	// Carl's TV starts through the relay: same owner, the lane is renewed (and Carl's laptop
	// session is replaced when the TV takes a session of its own).
	require.NoError(t, e.lane.AcquireFor(&profiles.Profile{ID: 3, Name: "Carl"}, "tv-carl"))
	_, err = e.reg.ReleaseByID(mustSession(t, e, "laptop"), sessions.ReasonReplaced)
	require.NoError(t, err)
	time.Sleep(200 * time.Millisecond) // the release wait polls every 50 ms
	require.True(t, e.laneBusy(), "the TV's start keeps the lane")
}

func mustSession(t *testing.T, e *failedStartEnv, client string) string {
	t.Helper()
	vs, ok := e.reg.Get(client)
	require.True(t, ok)
	return vs.ID
}
