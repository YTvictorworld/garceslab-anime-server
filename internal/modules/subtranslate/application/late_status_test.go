package application_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
)

// Garceslab Anime (#385 review): the state of a stream that was replaced must not take the device
// away from the file it watches now.

func (h *harness) tracksReads() int {
	h.ext.mu.Lock()
	defer h.ext.mu.Unlock()
	return h.ext.tracksReads
}

func watchingRequest(t *testing.T, h *harness, jobID, client string) (bool, bool) {
	t.Helper()
	rs, err := h.store.Requests(context.Background(), jobID)
	require.NoError(t, err)
	for _, r := range rs {
		if r.ClientID == client {
			return true, r.Watching
		}
	}
	return false, false
}

// Episode 3's state is slow (its header is being read); the device starts episode 4, which gets
// its job; then episode 3's start is cancelled and its read finishes. The device still watches
// episode 4's job, and episode 3's late answer records nothing for it.
func TestALateStateOfAReplacedStreamKeepsTheDeviceOnItsNewFile(t *testing.T) {
	h := newHarness(t)
	ep3, ep4 := file(150), file(151)
	h.ext.add(ep3, english(), 40)
	h.ext.add(ep4, english(), 40)
	block := make(chan struct{})
	h.ext.mu.Lock()
	h.ext.tracksBlock = block
	h.ext.mu.Unlock()

	ctx3, cancel3 := context.WithCancel(context.Background())
	done3 := make(chan struct{})
	go func() {
		defer close(done3)
		h.svc.StreamStatus(ctx3, req(ep3, 1, "web"))
	}()
	require.Eventually(t, func() bool { return h.tracksReads() == 1 }, 5*time.Second, time.Millisecond)

	// Episode 4 starts: its own read waits on the same block, so release it after the cancel.
	cancel3()
	h.ext.mu.Lock()
	h.ext.tracksBlock = nil
	h.ext.mu.Unlock()
	st4 := h.svc.StreamStatus(context.Background(), req(ep4, 1, "web"))
	require.NotEmpty(t, st4.JobID)
	close(block)
	select {
	case <-done3:
	case <-time.After(5 * time.Second):
		t.Fatal("episode 3's state never returned")
	}

	found, watching := watchingRequest(t, h, st4.JobID, "web")
	require.True(t, found)
	require.True(t, watching, "the device still watches episode 4")
	jobs, err := h.svc.ListJobs(context.Background(), application.JobFilter{})
	require.NoError(t, err)
	for _, j := range jobs {
		if j.ID != st4.JobID {
			found, watching := watchingRequest(t, h, j.ID, "web")
			require.False(t, found && watching, "episode 3's late answer made the device watch it")
		}
	}
}

// The same when episode 3's job already exists (another device translates it): a cancelled
// request joins nothing.
func TestACancelledStateJoinsNoJob(t *testing.T) {
	h := newHarness(t)
	ep3, ep4 := file(152), file(153)
	h.ext.add(ep3, english(), 40)
	h.ext.add(ep4, english(), 40)
	st3 := h.svc.StreamStatus(context.Background(), req(ep3, 1, "tv1"))
	st4 := h.svc.StreamStatus(context.Background(), req(ep4, 1, "web"))
	require.NotEqual(t, st3.JobID, st4.JobID)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h.svc.StreamStatus(ctx, req(ep3, 1, "web"))

	_, watching := watchingRequest(t, h, st4.JobID, "web")
	require.True(t, watching)
	found, _ := watchingRequest(t, h, st3.JobID, "web")
	require.False(t, found)
	// The live job of episode 4 still counts the device: its status shows how far ahead it is.
	got, err := h.svc.JobStatusFor(context.Background(), st4.JobID, "web")
	require.NoError(t, err)
	require.Equal(t, st4.JobID, got.JobID)
}

// The playback start and the "stream ready" event ask about the same file at once: its header
// is read once.
func TestTheTracksOfAFileAreReadOnceForRequestsAtTheSameMoment(t *testing.T) {
	h := newHarness(t)
	f := file(154)
	h.ext.add(f, english(), 20)
	block := make(chan struct{})
	h.ext.mu.Lock()
	h.ext.tracksBlock = block
	h.ext.mu.Unlock()
	joined := make(chan struct{}, 3)
	application.SetTracksJoined(h.svc, func() { joined <- struct{}{} })
	var wg sync.WaitGroup
	ids := make([]string, 3)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ids[i] = h.svc.StreamStatus(context.Background(), req(f, 1, "web")).JobID
		}(i)
	}
	// The read stays blocked until all three askers share it.
	for range ids {
		select {
		case <-joined:
		case <-time.After(5 * time.Second):
			t.Fatal("not every request reached the shared read")
		}
	}
	close(block)
	wg.Wait()
	require.Equal(t, 1, h.tracksReads())
	require.Equal(t, ids[0], ids[1])
	require.Equal(t, ids[0], ids[2])
}
