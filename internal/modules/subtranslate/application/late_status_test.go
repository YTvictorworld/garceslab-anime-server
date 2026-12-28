package application_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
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
	var sharedReads atomic.Int32
	application.SetTracksHooks(h.svc, func() { joined <- struct{}{} }, func() { sharedReads.Add(1) })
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
	// One shared read for the three requests. (The job then reads the header again for its own
	// extraction, at its own time: counting every read of the fake, as before, failed in CI when
	// that read came before the count.)
	require.EqualValues(t, 1, sharedReads.Load())
	require.Equal(t, ids[0], ids[1])
	require.Equal(t, ids[0], ids[2])
	// The job's extraction doesn't read the header again: the request that created it gives it the
	// header it read, also when another request joined first (CI: 2 reads, the joiner had loaded
	// the job without the header).
	h.waitDone(ids[0])
	require.Equal(t, 1, h.tracksReads())
}

// creatorHeldStore holds the request that creates a job (CreateJob answering created) until
// released, so another request at the same moment joins the job first.
type creatorHeldStore struct {
	application.Store
	release chan struct{}
}

func (c *creatorHeldStore) CreateJob(ctx context.Context, j application.Job) (application.Job, bool, error) {
	stored, created, err := c.Store.CreateJob(ctx, j)
	if created {
		<-c.release
	}
	return stored, created, err
}

// The CI failure above, made certain: the request that didn't create the job joins it first. It
// read the same header (the shared read), so the job it makes live has it and its extraction
// doesn't read it again.
func TestAJobJoinedBeforeItsCreatorFinishesHasTheHeader(t *testing.T) {
	held := &creatorHeldStore{release: make(chan struct{})}
	h := newHarnessWith(t, func(h *harness) {
		held.Store = h.store
		h.storePort = held
	})
	f := file(155)
	h.ext.add(f, english(), 20)
	block := make(chan struct{})
	h.ext.mu.Lock()
	h.ext.tracksBlock = block
	h.ext.mu.Unlock()
	joined := make(chan struct{}, 2)
	application.SetTracksHooks(h.svc, func() { joined <- struct{}{} }, nil)
	answers := make(chan string, 2)
	for i := 0; i < 2; i++ {
		go func() { answers <- h.svc.StreamStatus(context.Background(), req(f, 1, "web")).JobID }()
	}
	for i := 0; i < 2; i++ {
		select {
		case <-joined:
		case <-time.After(5 * time.Second):
			t.Fatal("not every request reached the shared read")
		}
	}
	close(block)
	var first string
	select {
	case first = <-answers: // the joiner (the creator is held)
	case <-time.After(5 * time.Second):
		t.Fatal("the request that joins never answered")
	}
	close(held.release)
	second := <-answers
	require.NotEmpty(t, first)
	require.Equal(t, first, second)
	h.waitDone(first)
	require.Equal(t, 1, h.tracksReads(), "the header was read once")
}

// staleCreateStore answers CreateJob with an old copy of the existing job (still queued) while
// the database has it cancelled: another request read the row before a cancel.
type staleCreateStore struct {
	application.Store
	stale *application.Job
}

func (c *staleCreateStore) CreateJob(ctx context.Context, j application.Job) (application.Job, bool, error) {
	if c.stale != nil {
		return *c.stale, false, nil
	}
	return c.Store.CreateJob(ctx, j)
}

// #376 review: a request that found the job created by another makes it live from the row it
// read; a job cancelled meanwhile must not come back from that stale row.
func TestAStaleRowDoesntBringACancelledJobBack(t *testing.T) {
	stale := &staleCreateStore{}
	h := newHarnessWith(t, func(h *harness) {
		stale.Store = h.store
		h.storePort = stale
	})
	f := file(156)
	h.ext.add(f, english(), 20)
	first := h.svc.StreamStatus(context.Background(), req(f, 1, "web"))
	require.NotEmpty(t, first.JobID)
	job, err := h.store.GetJob(context.Background(), first.JobID)
	require.NoError(t, err)
	copyOfRow := job
	copyOfRow.Status = domain.JobQueued
	require.NoError(t, h.svc.Cancel(context.Background(), first.JobID))

	stale.stale = &copyOfRow
	again := h.svc.StreamStatus(context.Background(), req(f, 1, "tv"))
	require.Equal(t, first.JobID, again.JobID)
	time.Sleep(50 * time.Millisecond)
	st, err := h.svc.JobStatusFor(context.Background(), first.JobID, "")
	require.NoError(t, err)
	require.Equal(t, subtranslate.StateCancelled, st.State, "the cancelled job stays cancelled")
}

// heldCancelStore holds the write of a job's "cancelled" (after Cancel took it out of live) until
// released, and can answer CreateJob with an old copy of the row.
type heldCancelStore struct {
	application.Store
	mu      sync.Mutex
	stale   *application.Job
	held    chan struct{}
	release chan struct{}
	once    sync.Once
}

func (c *heldCancelStore) CreateJob(ctx context.Context, j application.Job) (application.Job, bool, error) {
	c.mu.Lock()
	stale := c.stale
	c.mu.Unlock()
	if stale != nil {
		return *stale, false, nil
	}
	return c.Store.CreateJob(ctx, j)
}

func (c *heldCancelStore) UpdateJob(ctx context.Context, j application.Job) error {
	if j.Status == domain.JobCancelled {
		c.once.Do(func() {
			close(c.held)
			<-c.release
		})
	}
	return c.Store.UpdateJob(ctx, j)
}

// #376 review (race): Cancel took the job out of live and only then wrote "cancelled". A request
// working from an older row, in that gap, found the database still active and made the job live
// again; its worker then overwrote "cancelled". Cancel now marks the job ended under the lock.
func TestARequestDuringACancelDoesntBringTheJobBack(t *testing.T) {
	store := &heldCancelStore{held: make(chan struct{}), release: make(chan struct{})}
	h := newHarnessWith(t, func(h *harness) {
		store.Store = h.store
		h.storePort = store
	})
	f := file(157)
	h.ext.add(f, english(), 200)
	h.llm.Gate = make(chan struct{}) // the job stays live (no chunk finishes)
	var releaseOnce, gateOnce sync.Once
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(store.release) })
		gateOnce.Do(func() { close(h.llm.Gate) })
	})
	first := h.svc.StreamStatus(context.Background(), req(f, 1, "web"))
	require.NotEmpty(t, first.JobID)
	row, err := h.store.GetJob(context.Background(), first.JobID)
	require.NoError(t, err)

	cancelled := make(chan error, 1)
	go func() { cancelled <- h.svc.Cancel(context.Background(), first.JobID) }()
	select {
	case <-store.held: // out of live, "cancelled" not written yet
	case <-time.After(5 * time.Second):
		t.Fatal("the cancel never reached its write")
	}
	store.mu.Lock()
	store.stale = &row
	store.mu.Unlock()
	again := h.svc.StreamStatus(context.Background(), req(f, 1, "tv"))
	require.Equal(t, first.JobID, again.JobID)
	require.Equal(t, subtranslate.StateCancelled, again.State, "shown as cancelled, not queued again")
	releaseOnce.Do(func() { close(store.release) })
	require.NoError(t, <-cancelled)
	gateOnce.Do(func() { close(h.llm.Gate) })
	time.Sleep(100 * time.Millisecond)
	st, err := h.svc.JobStatusFor(context.Background(), first.JobID, "")
	require.NoError(t, err)
	require.Equal(t, subtranslate.StateCancelled, st.State, "the cancelled job stays cancelled")
}
