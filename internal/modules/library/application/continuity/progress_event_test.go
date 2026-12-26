package continuity

import (
	"context"
	"testing"
	"time"

	library "seanime/internal/modules/library/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/shared/eventbus"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime: a watch history update (the TV's PATCH /api/v1/continuity/item every ~15 s)
// publishes the profile's position in the episode; without a profile, a media or an episode
// nothing is published.
func TestUpdatePublishesTheEpisodeProgress(t *testing.T) {
	manager, _ := newHistoryTestManager(t)
	bus := eventbus.New(zerolog.Nop())
	t.Cleanup(bus.Close)
	manager.bus = bus
	sub, err := eventbus.Subscribe(bus, eventbus.NewTopic[library.EpisodeProgressEvent](library.EpisodeProgressTopic), eventbus.Options{Name: "test"})
	require.NoError(t, err)

	ctx := profiles.WithProfile(context.Background(), &profiles.Profile{ID: 3})
	require.NoError(t, manager.UpdateWatchHistoryItemCtx(ctx, &UpdateWatchHistoryItemOptions{
		Kind: ExternalPlayerKind, MediaId: 42, EpisodeNumber: 5, CurrentTime: 700, Duration: 1400,
	}))
	select {
	case ev := <-sub.C():
		assert.Equal(t, library.EpisodeProgressEvent{ProfileID: 3, MediaID: 42, Episode: 5, Position: 700, Duration: 1400}, ev)
	case <-time.After(5 * time.Second):
		t.Fatal("no progress event")
	}

	// No profile (the legacy single-user path), no episode: nothing.
	require.NoError(t, manager.UpdateWatchHistoryItemCtx(context.Background(), &UpdateWatchHistoryItemOptions{
		Kind: ExternalPlayerKind, MediaId: 42, EpisodeNumber: 5, CurrentTime: 800, Duration: 1400,
	}))
	require.NoError(t, manager.UpdateWatchHistoryItemCtx(ctx, &UpdateWatchHistoryItemOptions{
		Kind: ExternalPlayerKind, MediaId: 42, CurrentTime: 800, Duration: 1400,
	}))
	select {
	case ev := <-sub.C():
		t.Fatalf("unexpected event %+v", ev)
	default:
	}
}

// Without a bus (mobile/, tests) an update works as before.
func TestUpdateWithoutBus(t *testing.T) {
	manager, _ := newHistoryTestManager(t)
	ctx := profiles.WithProfile(context.Background(), &profiles.Profile{ID: 3})
	require.NoError(t, manager.UpdateWatchHistoryItemCtx(ctx, &UpdateWatchHistoryItemOptions{
		Kind: ExternalPlayerKind, MediaId: 42, EpisodeNumber: 5, CurrentTime: 700, Duration: 1400,
	}))
}
