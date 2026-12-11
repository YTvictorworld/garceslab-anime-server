package application

import (
	"context"
	"errors"
	"seanime/internal/modules/episodetags/contracts"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// fakeCatalog answers from a map of AniList id -> MAL id and status.
type fakeCatalog struct {
	anime map[int]struct {
		malID  int
		status string
	}
	err   error
	calls atomic.Int32
}

func (c *fakeCatalog) MalID(ctx context.Context, mediaID int) (int, string, error) {
	c.calls.Add(1)
	if c.err != nil {
		return 0, "", c.err
	}
	a := c.anime[mediaID]
	return a.malID, a.status, nil
}

func newFakeCatalog() *fakeCatalog {
	return &fakeCatalog{anime: map[int]struct {
		malID  int
		status string
	}{
		21:   {malID: 269, status: "FINISHED"}, // Bleach
		1000: {malID: 2, status: "RELEASING"},
		1001: {malID: 3, status: ""}, // status unknown: counts as airing
		5:    {malID: 0},             // no MAL id
	}}
}

func TestServiceDisabledAsksNobody(t *testing.T) {
	catalog := newFakeCatalog()
	r := NewService(catalog, nil).ForMedia(context.Background(), 21)
	assert.Equal(t, contracts.StatusUnavailable, r.Status)
	assert.Equal(t, 0, r.MalID)
	assert.NotNil(t, r.Episodes)
	assert.Equal(t, int32(0), catalog.calls.Load(), "disabled: the catalog isn't asked")

	var nilService *Service
	assert.Equal(t, contracts.StatusUnavailable, nilService.ForMedia(context.Background(), 21).Status)
}

func TestServiceWithoutMalIDIsUnavailable(t *testing.T) {
	clock, fetcher, cache := newFakes()
	m := testManager(t, clock, fetcher, cache)

	catalog := newFakeCatalog()
	s := NewService(catalog, m)
	assert.Equal(t, contracts.StatusUnavailable, s.ForMedia(context.Background(), 5).Status, "no MAL id")
	assert.Equal(t, contracts.StatusUnavailable, s.ForMedia(context.Background(), 404).Status, "not in the catalog")
	catalog.err = errors.New("AniList is down")
	assert.Equal(t, contracts.StatusUnavailable, s.ForMedia(context.Background(), 21).Status, "catalog error")
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, int32(0), fetcher.requests.Load())
}

func TestServiceUsesTheMalIDAndTheAiringStatus(t *testing.T) {
	clock, fetcher, cache := newFakes()
	fetcher.set(269, bleach())
	fetcher.set(2, allCanon(12))
	fetcher.set(3, allCanon(12))
	m := testManager(t, clock, fetcher, cache)
	s := NewService(newFakeCatalog(), m)
	ctx := context.Background()

	r := s.ForMedia(ctx, 21)
	assert.Equal(t, contracts.StatusPending, r.Status)
	assert.Equal(t, 269, r.MalID)
	waitFor(t, func() bool { return s.ForMedia(ctx, 21).Status == contracts.StatusReady })
	s.ForMedia(ctx, 1000)
	s.ForMedia(ctx, 1001)
	waitFor(t, func() bool {
		return s.ForMedia(ctx, 1000).Status == contracts.StatusReady && s.ForMedia(ctx, 1001).Status == contracts.StatusReady
	})
	assert.Equal(t, int32(3), fetcher.requests.Load())

	// Two days later: the airing ones (RELEASING, and the unknown status) are refreshed, the
	// finished one isn't.
	clock.Advance(48 * time.Hour)
	s.ForMedia(ctx, 21)
	s.ForMedia(ctx, 1000)
	s.ForMedia(ctx, 1001)
	waitFor(t, func() bool { return fetcher.requests.Load() == 5 })
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, int32(5), fetcher.requests.Load())
}
