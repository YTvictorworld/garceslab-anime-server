package viewersessions

import (
	"context"
	"testing"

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
