package catalogcache

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStaleLimit: an expired answer is a fallback only within Policy.StaleFor (7 days). Older
// ones are never served, from memory or disk, whether AniList failed or is marked down, also
// right after a restart before the cleanup ran (review of #204: they were served forever).
func TestStaleLimit(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir)
	h.anime(t, 21) // expires after 12 h
	h.upstream.set(func(f *fakeAniList) { f.fail = errFakeDown })

	h.clock.advance(12*time.Hour + 6*24*time.Hour) // expired 6 days ago
	assert.Equal(t, "v1", *h.anime(t, 21).Title.English, "inside the window (memory)")

	h.clock.advance(2 * 24 * time.Hour) // expired 8 days ago
	_, err := h.client.BaseAnimeByID(context.Background(), new(21))
	assert.ErrorIs(t, err, errFakeDown, "past the window: the error, not the old answer")
	h.working.Store(false)
	_, err = h.client.BaseAnimeByID(context.Background(), new(21))
	assert.ErrorIs(t, err, errFakeDown, "AniList marked down: still not the old answer")
	h.working.Store(true)
	require.NoError(t, h.cache.Close())

	// After a restart, before any cleanup: the row is still in the file.
	for _, tc := range []struct {
		name  string
		age   time.Duration
		serve bool
	}{
		{"expired 6 days ago", 12*time.Hour + 6*24*time.Hour, true},
		{"expired 8 days ago", 12*time.Hour + 8*24*time.Hour, false},
	} {
		again := newHarness(t, dir)
		again.clock.advance(tc.age)
		again.upstream.set(func(f *fakeAniList) { f.fail = errFakeDown })
		rows, _, err := again.cache.l2.count(context.Background(), again.clock.Now())
		require.NoError(t, err)
		require.Equal(t, int64(1), rows, "no cleanup ran")
		res, err := again.client.BaseAnimeByID(context.Background(), new(21))
		if tc.serve {
			require.NoError(t, err, tc.name)
			assert.Equal(t, "v1", *res.Media.Title.English, tc.name)
		} else {
			assert.ErrorIs(t, err, errFakeDown, tc.name)
		}
		require.NoError(t, again.cache.Close())
	}
}

// TestHungAniListIsCanceled: a request that hangs ends at Policy.FetchTimeout, and the next
// identical read starts a new request instead of joining the stuck one (review of #204).
func TestHungAniListIsCanceled(t *testing.T) {
	p := DefaultPolicy()
	p.FetchTimeout = 50 * time.Millisecond
	h := newHarness(t, "", WithPolicy(p))
	h.upstream.set(func(f *fakeAniList) { f.hang = true })

	start := time.Now()
	_, err := h.client.BaseAnimeByID(context.Background(), new(21))
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second)

	h.upstream.set(func(f *fakeAniList) { f.hang = false })
	assert.Equal(t, "v1", *h.anime(t, 21).Title.English, "a new request, not the stuck one")
	assert.Equal(t, 2, h.upstream.count("BaseAnimeByID"))
}

// TestCloseCancelsRequestsInFlight: Close cancels a hung AniList request (default 30 s
// deadline) instead of waiting for it (review of #204: Close waited with no bound).
func TestCloseCancelsRequestsInFlight(t *testing.T) {
	h := newHarness(t, "")
	started := make(chan struct{}, 1)
	h.upstream.set(func(f *fakeAniList) { f.hang = true; f.started = started })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := h.client.BaseAnimeByID(ctx, new(21))
		done <- err
	}()
	<-started
	cancel() // the caller gives up; the request goes on
	assert.ErrorIs(t, <-done, context.Canceled)

	start := time.Now()
	require.NoError(t, h.cache.Close())
	assert.Less(t, time.Since(start), 5*time.Second, "the request in flight was canceled")
}

// TestCloseContextGivesUp: with an AniList client that ignores cancellation, Close waits only
// until the stop context ends (host's stop timeout), and still closes the database.
func TestCloseContextGivesUp(t *testing.T) {
	h := newHarness(t, "")
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	h.upstream.set(func(f *fakeAniList) { f.block = release; f.started = started })
	go func() { _, _ = h.client.BaseAnimeByID(context.Background(), new(21)) }()
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := h.cache.CloseContext(ctx)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second)
	assert.Error(t, h.cache.l2.db.Ping(), "the database is closed")
	close(release) // let the stuck request end
}

// TestFileDeletedWhileRunning: when catalog-cache.db is deleted while the server runs, new
// connections open a new, empty file; the table is created again on the next read or write
// instead of every disk access failing until a restart (review of #204).
func TestFileDeletedWhileRunning(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir)
	h.anime(t, 21)
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(filepath.Join(dir, FileName+suffix))
	}
	h.cache.l2.db.SetMaxIdleConns(0) // drop the connections to the deleted file
	h.cache.l2.db.SetMaxIdleConns(2)

	h.anime(t, 22)
	assert.Zero(t, h.cache.Stats().DiskErrors)
	assert.FileExists(t, filepath.Join(dir, FileName))
	require.NoError(t, h.cache.Close())

	again := newHarness(t, dir)
	again.anime(t, 22)
	assert.Zero(t, again.upstream.count("BaseAnimeByID"), "22 was written to the new file")
}

// TestSchemaVersion: a file with another schema version (or none) gets the table created again
// with the current layout; the version is kept in PRAGMA user_version.
func TestSchemaVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	old, err := openDiskPath(path)
	require.NoError(t, err)
	_, err = old.db.Exec(`DROP TABLE catalog_cache; CREATE TABLE catalog_cache (bucket TEXT, key TEXT, value TEXT); PRAGMA user_version = 0;`)
	require.NoError(t, err)
	require.NoError(t, old.close())

	h := newHarness(t, dir)
	var version int
	require.NoError(t, h.cache.l2.db.QueryRow(`PRAGMA user_version`).Scan(&version))
	assert.Equal(t, schemaVersion, version)
	h.anime(t, 21)
	var hits sql.NullInt64
	require.NoError(t, h.cache.l2.db.QueryRow(`SELECT hits FROM catalog_cache`).Scan(&hits), "the current columns")
	assert.Zero(t, h.cache.Stats().DiskErrors)
}

// TestOpenThenCloseContext: a started cache closes within the context it is given.
func TestOpenThenCloseContext(t *testing.T) {
	c, err := Open(t.TempDir(), zerolog.Nop())
	require.NoError(t, err)
	c.Start()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, c.CloseContext(ctx))
	require.NoError(t, c.CloseContext(ctx), "twice")
}

// TestScheduleCountdownsAreRecomputed: in cached schedules and "recently aired" lists, every
// timeUntilAiring next to an airingAt counts from now.
func TestScheduleCountdownsAreRecomputed(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	in := []byte(`{"Page":{"airingSchedules":[{"airingAt":1000100,"timeUntilAiring":999,"media":{"nextAiringEpisode":{"airingAt":999000,"timeUntilAiring":5}}}]}}`)
	out := string(freshenJSON(in, now))
	assert.JSONEq(t, `{"Page":{"airingSchedules":[{"airingAt":1000100,"timeUntilAiring":100,"media":{"nextAiringEpisode":{"airingAt":999000,"timeUntilAiring":0}}}]}}`, out)
	plain := []byte(`{"a":1}`)
	assert.Equal(t, plain, freshenJSON(plain, now), "nothing to change: the same bytes")
}

// TestOwnDeadlineIsNotAnAniListFailure: the cache's own deadline (FetchTimeout) is not reported
// to the AniList health state, so slow, rate-limited requests can't switch the server to
// "AniList is down"; real errors still are (review of #204).
func TestOwnDeadlineIsNotAnAniListFailure(t *testing.T) {
	p := DefaultPolicy()
	p.FetchTimeout = 30 * time.Millisecond
	h := newHarness(t, "", WithPolicy(p))
	h.upstream.set(func(f *fakeAniList) { f.hang = true })
	for id := 1; id <= 5; id++ { // more than the 4-in-30 s threshold
		_, err := h.client.BaseAnimeByID(context.Background(), new(id))
		assert.ErrorIs(t, err, context.DeadlineExceeded)
	}
	assert.Empty(t, h.reported(), "no failure reported for the cache's own deadline")

	h.upstream.set(func(f *fakeAniList) { f.hang = false; f.fail = errFakeDown })
	_, err := h.client.BaseAnimeByID(context.Background(), new(9))
	assert.ErrorIs(t, err, errFakeDown)
	assert.Equal(t, []error{errFakeDown}, h.reported(), "a real error is reported")
}

// TestRateLimitWaitWithinTheTimeout: a request that waits (as for a 429's Retry-After) less than
// FetchTimeout completes, is served and cached, and is reported as a success.
func TestRateLimitWaitWithinTheTimeout(t *testing.T) {
	p := DefaultPolicy()
	p.FetchTimeout = 2 * time.Second
	h := newHarness(t, "", WithPolicy(p))
	h.upstream.set(func(f *fakeAniList) { f.delay = 200 * time.Millisecond })
	assert.Equal(t, "v1", *h.anime(t, 21).Title.English)
	assert.Equal(t, []error{nil}, h.reported())
	h.anime(t, 21)
	assert.Equal(t, 1, h.upstream.count("BaseAnimeByID"), "cached")
	assert.Greater(t, DefaultPolicy().FetchTimeout, 61*time.Second, "longer than a Retry-After: 60 wait")
}
