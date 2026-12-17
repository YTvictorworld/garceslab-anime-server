package catalogcache

import (
	"context"
	"os"
	"path/filepath"
	"seanime/internal/modules/catalog/contracts/anilist"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCacheFirst: the second read of the same anime is answered from memory, without AniList.
func TestCacheFirst(t *testing.T) {
	h := newHarness(t, "")

	assert.Equal(t, "v1", *h.anime(t, 21).Title.English)
	h.upstream.set(func(f *fakeAniList) { f.title = "v2" })
	assert.Equal(t, "v1", *h.anime(t, 21).Title.English, "cached: AniList is not asked again")
	assert.Equal(t, 1, h.upstream.count("BaseAnimeByID"))

	s := h.cache.Stats()
	assert.Equal(t, uint64(1), s.Misses)
	assert.Equal(t, uint64(1), s.MemoryHits)
	assert.Equal(t, int64(1), s.DiskRows)
	assert.Equal(t, []error{nil}, h.reported(), "the AniList answer is reported to the health state")
}

// TestCallerGetsItsOwnCopy: callers change what they get (#181); a cached answer is decoded
// again for every caller.
func TestCallerGetsItsOwnCopy(t *testing.T) {
	h := newHarness(t, "")
	first := h.anime(t, 21)
	*first.Title.English = "changed by the caller"
	second := h.anime(t, 21)
	assert.Equal(t, "v1", *second.Title.English)
	assert.NotSame(t, first, second)
}

// TestMemoryEviction: L1 keeps the MemoryEntries most recently used answers; an evicted one
// comes back from L2 without asking AniList.
func TestMemoryEviction(t *testing.T) {
	p := DefaultPolicy()
	p.MemoryEntries = 2
	h := newHarness(t, "", WithPolicy(p))

	h.anime(t, 1)
	h.anime(t, 2)
	h.anime(t, 1) // 1 is now the most recently used
	h.anime(t, 3) // evicts 2
	_, ok := h.cache.l1.get(request{scope: "anon", bucket: BucketBaseAnime, key: keyOf(new(2))}.flightKey())
	assert.False(t, ok, "2 was evicted")
	_, ok = h.cache.l1.get(request{scope: "anon", bucket: BucketBaseAnime, key: keyOf(new(1))}.flightKey())
	assert.True(t, ok, "1 was used recently and stays")
	size, evicted := h.cache.l1.stats()
	assert.Equal(t, 2, size)
	assert.Equal(t, uint64(1), evicted)

	h.anime(t, 2)
	assert.Equal(t, 3, h.upstream.count("BaseAnimeByID"), "2 came back from disk")
	assert.Equal(t, uint64(1), h.cache.Stats().DiskHits)
}

func TestMemoryLRU(t *testing.T) {
	m := newMemory(3)
	for _, k := range []string{"a", "b", "c"} {
		m.put(k, entry{value: []byte(k)})
	}
	m.get("a")
	m.put("d", entry{})
	m.put("b", entry{}) // b was evicted: added again, evicts c
	_, okA := m.get("a")
	_, okC := m.get("c")
	assert.True(t, okA)
	assert.False(t, okC)
	size, evicted := m.stats()
	assert.Equal(t, 3, size)
	assert.Equal(t, uint64(2), evicted)
	assert.Equal(t, 1, newMemory(0).capacity, "at least one entry")
}

// TestPersistsAcrossRestart: answers kept in catalog-cache.db are served after a restart
// without asking AniList (no cold start).
func TestPersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir)
	h.anime(t, 21)
	require.NoError(t, h.cache.Close())
	assert.FileExists(t, filepath.Join(dir, FileName))

	again := newHarness(t, dir)
	assert.Equal(t, "v1", *again.anime(t, 21).Title.English)
	assert.Zero(t, again.upstream.count("BaseAnimeByID"), "served from catalog-cache.db")
	assert.Equal(t, uint64(1), again.cache.Stats().DiskHits)
}

// TestDeletingTheFileIsSafe: without catalog-cache.db the cache starts empty and fills again;
// a file that isn't a cache database is replaced.
func TestDeletingTheFileIsSafe(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir)
	h.anime(t, 21)
	require.NoError(t, h.cache.Close())
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(filepath.Join(dir, FileName+suffix))
	}

	again := newHarness(t, dir)
	again.anime(t, 21)
	assert.Equal(t, 1, again.upstream.count("BaseAnimeByID"), "empty again: asked AniList")
	require.NoError(t, again.cache.Close())

	require.NoError(t, os.WriteFile(filepath.Join(dir, FileName), []byte("not a database, just junk bytes for the test"), 0o600))
	_ = os.Remove(filepath.Join(dir, FileName+"-wal"))
	_ = os.Remove(filepath.Join(dir, FileName+"-shm"))
	broken := newHarness(t, dir)
	broken.anime(t, 21)
	assert.Equal(t, 1, broken.upstream.count("BaseAnimeByID"))
	assert.Equal(t, int64(1), broken.cache.Stats().DiskRows, "a new database")
}

// TestPragmas: the `_pragma=` options are applied (the mattn-style ones are ignored, #177).
func TestPragmas(t *testing.T) {
	h := newHarness(t, t.TempDir())
	var mode string
	var sync, busy int
	require.NoError(t, h.cache.l2.db.QueryRow("PRAGMA journal_mode").Scan(&mode))
	require.NoError(t, h.cache.l2.db.QueryRow("PRAGMA synchronous").Scan(&sync))
	require.NoError(t, h.cache.l2.db.QueryRow("PRAGMA busy_timeout").Scan(&busy))
	assert.Equal(t, "wal", mode)
	assert.Equal(t, 1, sync, "NORMAL")
	assert.Equal(t, 5000, busy)
}

// TestRowColumns: each row keeps bucket, key, JSON value, fetched_at, expires_at, hits and
// last_hit_at (hits counted in memory are written by the flush).
func TestRowColumns(t *testing.T) {
	h := newHarness(t, "")
	h.anime(t, 21)
	h.clock.advance(time.Minute)
	h.anime(t, 21)
	h.anime(t, 21)
	h.cache.flushHits()

	var bucket, key, value string
	var fetched, expires, hits int64
	var lastHit *int64
	require.NoError(t, h.cache.l2.db.QueryRow(`SELECT bucket, key, value, fetched_at, expires_at, hits, last_hit_at FROM catalog_cache`).
		Scan(&bucket, &key, &value, &fetched, &expires, &hits, &lastHit))
	assert.Equal(t, BucketBaseAnime, bucket)
	assert.Equal(t, "anon|[21]", key)
	assert.Contains(t, value, `"english":"v1"`)
	start := newClock().Now()
	assert.Equal(t, start.UnixMilli(), fetched)
	assert.Equal(t, start.Add(12*time.Hour).UnixMilli(), expires)
	assert.Equal(t, int64(2), hits)
	require.NotNil(t, lastHit)
	assert.Equal(t, start.Add(time.Minute).UnixMilli(), *lastHit)
}

// TestTTLExpiry: an answer is served until its bucket's TTL ends, then AniList is asked again.
func TestTTLExpiry(t *testing.T) {
	h := newHarness(t, "")
	ctx := context.Background()

	h.anime(t, 21)
	_, err := h.client.AnimeDetailsByID(ctx, new(21))
	require.NoError(t, err)
	_, err = h.client.AnimeAiringScheduleRaw(ctx, []*int{new(21)})
	require.NoError(t, err)

	h.clock.advance(16 * time.Minute) // schedule: 15 min
	h.anime(t, 21)
	_, _ = h.client.AnimeDetailsByID(ctx, new(21))
	_, _ = h.client.AnimeAiringScheduleRaw(ctx, []*int{new(21)})
	assert.Equal(t, 1, h.upstream.count("BaseAnimeByID"))
	assert.Equal(t, 1, h.upstream.count("AnimeDetailsByID"))
	assert.Equal(t, 2, h.upstream.count("AnimeAiringScheduleRaw"), "the schedule expired")

	h.clock.advance(12 * time.Hour) // base anime: 12 h
	h.upstream.set(func(f *fakeAniList) { f.title = "v2" })
	assert.Equal(t, "v2", *h.anime(t, 21).Title.English, "expired: a new answer")
	_, _ = h.client.AnimeDetailsByID(ctx, new(21))
	assert.Equal(t, 1, h.upstream.count("AnimeDetailsByID"), "details: 24 h")

	h.clock.advance(12 * time.Hour)
	_, _ = h.client.AnimeDetailsByID(ctx, new(21))
	assert.Equal(t, 2, h.upstream.count("AnimeDetailsByID"))
}

// TestAiringAnimeExpiresAfterItsNextEpisode: an airing anime is asked again a few minutes
// after its next episode airs, and the cached "seconds until it airs" counts from now.
func TestAiringAnimeExpiresAfterItsNextEpisode(t *testing.T) {
	h := newHarness(t, "")
	airsAt := h.clock.Now().Add(2 * time.Hour)
	h.upstream.set(func(f *fakeAniList) { f.airing = int(airsAt.Unix()) })

	m := h.anime(t, 21)
	assert.Equal(t, 2*60*60, m.NextAiringEpisode.TimeUntilAiring, "computed from now, not AniList's")

	h.clock.advance(time.Hour)
	m = h.anime(t, 21)
	assert.Equal(t, 60*60, m.NextAiringEpisode.TimeUntilAiring)
	assert.Equal(t, 1, h.upstream.count("BaseAnimeByID"))

	h.clock.advance(time.Hour + 6*time.Minute) // aired 6 min ago (margin: 5 min)
	h.anime(t, 21)
	assert.Equal(t, 2, h.upstream.count("BaseAnimeByID"))

	// AniList still says the episode airs in the past: asked again after a minute, not on
	// every read.
	h.anime(t, 21)
	assert.Equal(t, 2, h.upstream.count("BaseAnimeByID"))
	h.clock.advance(61 * time.Second)
	h.anime(t, 21)
	assert.Equal(t, 3, h.upstream.count("BaseAnimeByID"))
}

// TestSingleFlight: identical requests made at the same time are one AniList call.
func TestSingleFlight(t *testing.T) {
	h := newHarness(t, "")
	release := make(chan struct{})
	started := make(chan struct{}, 100)
	h.upstream.set(func(f *fakeAniList) { f.block = release; f.started = started })

	const n = 50
	var wg sync.WaitGroup
	results := make(chan string, n)
	for range n {
		wg.Go(func() {
			res, err := h.client.BaseAnimeByID(context.Background(), new(21))
			if assert.NoError(t, err) {
				results <- *res.Media.Title.English
			}
		})
	}
	<-started
	// Let the other callers reach the request in flight (they never start their own).
	eventually(t, func() bool { return h.cache.Stats().Misses == 1 }, "one miss")
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	close(results)

	assert.Equal(t, 1, h.upstream.count("BaseAnimeByID"), "one AniList call for %d callers", n)
	for title := range results {
		assert.Equal(t, "v1", title)
	}
	s := h.cache.Stats()
	assert.Equal(t, uint64(1), s.Misses)
	assert.Equal(t, uint64(n-1), s.Coalesced+s.MemoryHits+s.DiskHits, "the others joined the request in flight (or, late, hit the cache)")
}

// TestSingleFlightCallerCanGiveUp: a caller whose context ends stops waiting; the request goes
// on for the others and its answer is cached.
func TestSingleFlightCallerCanGiveUp(t *testing.T) {
	h := newHarness(t, "")
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	h.upstream.set(func(f *fakeAniList) { f.block = release; f.started = started })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := h.client.BaseAnimeByID(ctx, new(21))
		done <- err
	}()
	<-started
	cancel()
	assert.ErrorIs(t, <-done, context.Canceled)

	h.upstream.set(func(f *fakeAniList) { f.started = nil })
	close(release)
	eventually(t, func() bool { return h.cache.Stats().DiskRows == 1 }, "the answer was cached anyway")
	h.anime(t, 21)
	assert.Equal(t, 1, h.upstream.count("BaseAnimeByID"))
}

// TestStaleFallback: when AniList fails, an expired answer is served (the "AniList is down"
// fallback of the old file cache); with nothing cached the error comes back.
func TestStaleFallback(t *testing.T) {
	h := newHarness(t, t.TempDir())
	h.anime(t, 21)
	h.clock.advance(13 * time.Hour) // expired

	h.upstream.set(func(f *fakeAniList) { f.fail = errFakeDown })
	m := h.anime(t, 21)
	assert.Equal(t, "v1", *m.Title.English, "the expired answer")
	assert.Equal(t, 2, h.upstream.count("BaseAnimeByID"), "AniList was asked first")
	assert.ErrorIs(t, h.reported()[1], errFakeDown, "the failure is reported to the health state")

	_, err := h.client.BaseAnimeByID(context.Background(), new(99))
	assert.ErrorIs(t, err, errFakeDown, "nothing cached: the error")

	// After a restart (memory empty), the expired answer still comes from disk.
	require.NoError(t, h.cache.Close())
	again := newHarness(t, filepath.Dir(h.cache.Path()))
	again.clock.advance(13 * time.Hour)
	again.upstream.set(func(f *fakeAniList) { f.fail = errFakeDown })
	assert.Equal(t, "v1", *again.anime(t, 21).Title.English)
	s := again.cache.Stats()
	assert.Equal(t, uint64(1), s.StaleServed)
	assert.Equal(t, uint64(1), s.UpstreamErrors)
}

// TestStaleWhileAniListIsDown: while AniList is marked down, an expired answer is served at
// once and refreshed in the background.
func TestStaleWhileAniListIsDown(t *testing.T) {
	h := newHarness(t, "")
	h.anime(t, 21)
	h.clock.advance(13 * time.Hour)
	h.working.Store(false)
	h.upstream.set(func(f *fakeAniList) { f.title = "v2" })

	assert.Equal(t, "v1", *h.anime(t, 21).Title.English, "at once, without waiting for AniList")
	eventually(t, func() bool { return h.upstream.count("BaseAnimeByID") == 2 }, "refreshed in the background")
	eventually(t, func() bool {
		e, ok := h.cache.l1.get(request{scope: "anon", bucket: BucketBaseAnime, key: keyOf(new(21))}.flightKey())
		return ok && e.expiresAt.After(h.clock.Now())
	}, "the new answer is cached")
	assert.Equal(t, "v2", *h.anime(t, 21).Title.English)

	// Down and nothing cached: AniList is asked (the caller has nothing else).
	h.anime(t, 22)
	assert.Equal(t, 3, h.upstream.count("BaseAnimeByID"))
}

// TestPerUserDataIsNotCached: the user's collections, viewer, list changes and raw queries go
// to the per-user layer every time (network first, per-user keys, the queue), never to the
// catalog cache, and one user's answer is never another's.
func TestPerUserDataIsNotCached(t *testing.T) {
	h := newHarness(t, "")
	ctx := context.Background()

	alice, err := h.client.AnimeCollection(ctx, new("alice"))
	require.NoError(t, err)
	bob, err := h.client.AnimeCollection(ctx, new("bob"))
	require.NoError(t, err)
	_, err = h.client.AnimeCollection(ctx, new("alice"))
	require.NoError(t, err)
	assert.Equal(t, "alice", *alice.MediaListCollection.Lists[0].Name)
	assert.Equal(t, "bob", *bob.MediaListCollection.Lists[0].Name)
	assert.Equal(t, []string{"alice", "bob", "alice"}, h.perUser.users, "every collection read reaches the per-user layer")

	_, err = h.client.GetViewer(ctx)
	require.NoError(t, err)
	_, err = h.client.GetViewer(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, h.perUser.count("GetViewer"))
	_, err = h.client.UpdateMediaListEntryProgress(ctx, new(21), new(3), nil)
	require.NoError(t, err)
	assert.Equal(t, 1, h.perUser.count("UpdateMediaListEntryProgress"))
	_, err = h.client.CustomQuery([]byte(`{}`), nil)
	require.NoError(t, err)
	assert.Equal(t, 1, h.perUser.count("CustomQuery"))

	// "onList" searches depend on the user's list: per-user too.
	_, err = h.client.SearchBaseAnimeByIds(ctx, []*int{new(1)}, nil, nil, nil, new(true), nil, nil, nil, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, h.perUser.count("SearchBaseAnimeByIds"))
	assert.Zero(t, h.upstream.count("SearchBaseAnimeByIds"))
	_, err = h.client.SearchBaseAnimeByIds(ctx, []*int{new(1)}, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, h.upstream.count("SearchBaseAnimeByIds"), "without onList: catalog data")

	assert.Equal(t, int64(1), h.cache.Stats().DiskRows, "only the catalog search is in catalog-cache.db")
	assert.Same(t, h.perUser, h.client.Unwrap())
	assert.Equal(t, h.perUser.IsAuthenticated(), h.client.IsAuthenticated())
}

// TestLoggedInAnswersAreKeptApart: a logged-in client and an anonymous one don't share
// answers (a few fields depend on who asks).
func TestLoggedInAnswersAreKeptApart(t *testing.T) {
	h := newHarness(t, "")
	authed := newFakeAniList()
	authed.authed = true
	authed.title = "as the user"
	other := h.wrap(authed)

	h.anime(t, 21)
	res, err := other.BaseAnimeByID(context.Background(), new(21))
	require.NoError(t, err)
	assert.Equal(t, "as the user", *res.Media.Title.English)
	assert.Equal(t, 1, authed.count("BaseAnimeByID"))

	// Two clients of the same kind share the cache (the platform and the profiles runtime).
	sameKind := h.wrap(newFakeAniList())
	res, err = sameKind.BaseAnimeByID(context.Background(), new(21))
	require.NoError(t, err)
	assert.Equal(t, "v1", *res.Media.Title.English)
}

// TestKeys: different parameters never share a key; the order of id lists doesn't matter,
// the order of sorts does.
func TestKeys(t *testing.T) {
	assert.Equal(t, `[21]`, keyOf(new(21)))
	assert.Equal(t, `[null,"x"]`, keyOf((*int)(nil), "x"))
	assert.NotEqual(t, keyOf(new(""), "x"), keyOf("x"))
	assert.Equal(t, keyOf([]*int{new(2), new(1)}), keyOf([]*int{new(1), nil, new(2)}))
	assert.Equal(t, keyOf([]*string{new("b"), new("a")}), keyOf([]*string{new("a"), new("b")}))
	assert.NotEqual(t, keyOf([]*int{new(1), new(2)}), keyOf(new(1), new(2)))
	assert.NotEqual(t, keyOf([]*int(nil)), keyOf([]*int{}))

	h := newHarness(t, "")
	ctx := context.Background()
	_, err := h.client.ListAnime(ctx, new(1), new("a"), nil, nil, nil, nil, []*string{new("Isekai")}, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	_, err = h.client.ListAnime(ctx, new(1), new("a"), nil, nil, nil, nil, []*string{new("Romance")}, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 2, h.upstream.count("ListAnime"), "other tags: another answer (#186)")
}

// TestCleanup: rows that expired more than StaleFor ago are deleted (younger expired rows stay
// for the fallback), and the least recently used go while the disk is over MaxDiskBytes.
func TestCleanup(t *testing.T) {
	p := DefaultPolicy()
	p.StaleFor = 24 * time.Hour
	h := newHarness(t, "", WithPolicy(p))
	ctx := context.Background()

	_, err := h.client.AnimeAiringScheduleRaw(ctx, []*int{new(1)}) // expires in 15 min
	require.NoError(t, err)
	h.anime(t, 21) // expires in 12 h
	h.clock.advance(25 * time.Hour)
	h.anime(t, 22)

	h.cache.Cleanup()
	rows, expired, err := h.cache.l2.count(ctx, h.clock.Now())
	require.NoError(t, err)
	assert.Equal(t, int64(2), rows, "the schedule expired more than a day ago and went; 21 stays")
	assert.Equal(t, int64(1), expired)

	// The size bound: the least recently used go first.
	h.clock.advance(time.Minute)
	h.anime(t, 21) // expired: fetched again, now the most recent
	h.cache.policy.MaxDiskBytes = 1
	h.cache.Cleanup()
	rows, _, err = h.cache.l2.count(ctx, h.clock.Now())
	require.NoError(t, err)
	assert.Zero(t, rows, "everything is over one byte")
}

// TestCleanupSizeBoundKeepsTheRecent: the size bound deletes exactly the least recently used
// rows that make the values fit (in bytes), in one pass.
func TestCleanupSizeBoundKeepsTheRecent(t *testing.T) {
	h := newHarness(t, "")
	ctx := context.Background()
	for id := 100; id < 220; id++ { // three digits each: every value has the same size
		h.anime(t, id)
		h.clock.advance(time.Second)
	}
	h.anime(t, 100) // a memory hit: 100 is now the most recently used
	h.cache.flushHits()
	var one int64
	require.NoError(t, h.cache.l2.db.QueryRow(`SELECT LENGTH(value) FROM catalog_cache LIMIT 1`).Scan(&one))
	var bytes int64
	require.NoError(t, h.cache.l2.db.QueryRow(`SELECT LENGTH(CAST(value AS BLOB)) FROM catalog_cache LIMIT 1`).Scan(&bytes))
	assert.Equal(t, bytes, one, "LENGTH counts bytes (the value is a BLOB)")

	deleted, err := h.cache.l2.cleanup(ctx, h.clock.Now(), time.Hour, one*60)
	require.NoError(t, err)
	assert.Equal(t, int64(60), deleted, "just enough to fit")
	var oldest int
	require.NoError(t, h.cache.l2.db.QueryRow(`SELECT MIN(CAST(substr(key, 7, length(key) - 7) AS INTEGER)) FROM catalog_cache WHERE key != 'anon|[100]'`).Scan(&oldest))
	assert.Equal(t, 161, oldest, "the most recently fetched stay")
	var kept int
	require.NoError(t, h.cache.l2.db.QueryRow(`SELECT COUNT(*) FROM catalog_cache WHERE key = 'anon|[100]'`).Scan(&kept))
	assert.Equal(t, 1, kept, "the oldest fetched but most recently used stays")
}

// TestStartRunsCleanupAndFlushesHits: Start runs the cleanup at once and periodically, and
// Close stops it.
func TestStartRunsCleanupAndFlushesHits(t *testing.T) {
	p := DefaultPolicy()
	p.CleanupEvery = 10 * time.Millisecond
	p.HitFlushEvery = 5 * time.Millisecond
	h := newHarness(t, "", WithPolicy(p))
	h.anime(t, 21)
	h.anime(t, 21)
	h.cache.Start()
	h.cache.Start() // twice: nothing more
	eventually(t, func() bool {
		var hits int
		_ = h.cache.l2.db.QueryRow(`SELECT hits FROM catalog_cache`).Scan(&hits)
		return hits == 1
	}, "hit flushed")
	require.NoError(t, h.cache.Close())
	require.NoError(t, h.cache.Close(), "twice")
}

// TestReadsAfterClose: after Close (the server stopping) reads still work, without the disk.
func TestReadsAfterClose(t *testing.T) {
	h := newHarness(t, "")
	h.anime(t, 21)
	require.NoError(t, h.cache.Close())
	assert.Equal(t, "v1", *h.anime(t, 21).Title.English, "from memory")
	h.anime(t, 22)
	assert.Equal(t, 2, h.upstream.count("BaseAnimeByID"))
	assert.Zero(t, h.cache.Stats().DiskErrors)
}

// TestCachingSwitchedOff: with the "disable the AniList cache layer" setting, every read
// goes to AniList and nothing is stored.
func TestCachingSwitchedOff(t *testing.T) {
	h := newHarness(t, "")
	h.enabled.Store(false)
	h.anime(t, 21)
	h.anime(t, 21)
	assert.Equal(t, 2, h.upstream.count("BaseAnimeByID"))
	assert.Zero(t, h.cache.Stats().DiskRows)
	h.upstream.set(func(f *fakeAniList) { f.fail = errFakeDown })
	_, err := h.client.BaseAnimeByID(context.Background(), new(21))
	assert.ErrorIs(t, err, errFakeDown)
}

// TestOpenFailsOnAnUnusableFolder: a data folder that is a file can't hold the database.
func TestOpenFailsOnAnUnusableFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	_, err := Open(file, zerolog.Nop())
	assert.Error(t, err)
}

// TestEmptyAnswerIsNotAFailure: AniList answering nothing (no error) is an error for the caller,
// as in the cache layer, but not an AniList failure for the health state, and nothing is cached.
func TestEmptyAnswerIsNotAFailure(t *testing.T) {
	h := newHarness(t, "")
	_, err := cached(context.Background(), h.client, BucketBaseAnime, keyOf(1), func(context.Context, anilist.AnilistClient) (*anilist.BaseAnimeByID, error) {
		return nil, nil
	}, nil)
	assert.ErrorIs(t, err, errEmptyAnswer)
	assert.Equal(t, []error{nil}, h.reported())
	assert.Zero(t, h.cache.Stats().DiskRows)
}
