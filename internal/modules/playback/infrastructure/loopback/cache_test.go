package loopback

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// dirBytes is what the files under dir hold.
func dirBytes(t *testing.T, dir string) int64 {
	t.Helper()
	var n int64
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n += info.Size()
		}
		return nil
	})
	return n
}

func cappedServer(t *testing.T, perSession, total int64) (*Server, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "sources")
	logger := zerolog.Nop()
	s, err := New(&logger, Options{CacheDir: dir, SessionCacheCap: perSession, TotalCacheCap: total})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s, dir
}

// Regression (test server, #100): a file bigger than the cap read from start to end, as an ffmpeg
// converting faster than the episode plays does, leaves at most the cap on disk (before, the whole
// file stayed in the system's temporary folder, a RAM disk in the container). What stays is the
// window the reader passed last; a read behind it is fetched again and still correct.
func TestCache_CapHoldsForAFileBiggerThanTheCap(t *testing.T) {
	debrid := newFakeDebrid(t, 100_000)
	s, dir := cappedServer(t, 10_000, 100_000)
	s.chunk = 1000
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)

	for pos := 0; pos < 100_000; pos += 5000 {
		a := get(t, u, "bytes="+strconv.Itoa(pos)+"-"+strconv.Itoa(pos+4999), http.MethodGet)
		require.Equal(t, debrid.file[pos:pos+5000], a.body)
		require.LessOrEqual(t, dirBytes(t, dir), int64(10_000), "at %d", pos)
	}
	sc := s.sessions["s1"].cache
	used, total := s.cache.usage(sc)
	require.Equal(t, int64(10_000), used)
	require.Equal(t, int64(10_000), total)
	require.Equal(t, used, dirBytes(t, dir), "the accounting is what is on disk")

	// The last window is served from disk; the start of the file is fetched again.
	sentBefore, _ := debrid.sent()
	require.Equal(t, debrid.file[95_000:], get(t, u, "bytes=95000-99999", http.MethodGet).body)
	sentAfter, _ := debrid.sent()
	require.Equal(t, sentBefore, sentAfter)
	require.Equal(t, debrid.file[:3000], get(t, u, "bytes=0-2999", http.MethodGet).body)
	sentAgain, _ := debrid.sent()
	require.Equal(t, sentAfter+3000, sentAgain)
	require.LessOrEqual(t, dirBytes(t, dir), int64(10_000))

	// Ending the session removes its folder and its bytes.
	s.Unregister("s1")
	require.Zero(t, dirBytes(t, dir))
	_, total = s.cache.usage(sc)
	require.Zero(t, total)
}

// The cap for all sessions holds too: the least recently read pieces go, whichever session.
func TestCache_TotalCapAcrossSessions(t *testing.T) {
	debrid := newFakeDebrid(t, 30_000)
	s, dir := cappedServer(t, 20_000, 25_000)
	s.chunk = 1000
	var urls []string
	for _, id := range []string{"a", "b", "c"} {
		up, _ := fastUpstream(debrid.link())
		u, err := s.Register(id, up)
		require.NoError(t, err)
		urls = append(urls, u)
	}
	for _, u := range urls {
		require.Equal(t, debrid.file[:20_000], get(t, u, "bytes=0-19999", http.MethodGet).body)
		require.LessOrEqual(t, dirBytes(t, dir), int64(25_000))
	}
	_, total := s.cache.usage(s.sessions["c"].cache)
	require.Equal(t, int64(25_000), total)
	used, _ := s.cache.usage(s.sessions["c"].cache)
	require.Equal(t, int64(20_000), used, "the session read last keeps its pieces")
}

// The cache lives in the folder it is given, and a previous run's pieces are removed at start.
func TestCache_FolderOnDiskAndLeftoversRemoved(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sources")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "old-1"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "old-1", "0-1.part"), []byte("stale"), 0o600))
	logger := zerolog.Nop()
	s, err := New(&logger, Options{CacheDir: dir})
	require.NoError(t, err)
	defer s.Close()
	require.NoFileExists(t, filepath.Join(dir, "old-1", "0-1.part"))

	debrid := newFakeDebrid(t, 5000)
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)
	require.Equal(t, debrid.file, get(t, u, "bytes=0-4999", http.MethodGet).body)
	require.Equal(t, int64(5000), dirBytes(t, dir))
	require.NoError(t, s.Close())
	require.NoDirExists(t, dir)
}

// A cache folder emptied under a running session (Settings' "clear the transcode cache") or one
// that can't be written doesn't fail the answers: they come from the service.
func TestCache_UnwritableFolderStillServes(t *testing.T) {
	debrid := newFakeDebrid(t, 5000)
	s, dir := cappedServer(t, 0, 0)
	s.chunk = 1000
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)
	require.Equal(t, debrid.file[:2000], get(t, u, "bytes=0-1999", http.MethodGet).body)
	require.NoError(t, os.RemoveAll(dir))
	require.Equal(t, debrid.file[:3000], get(t, u, "bytes=0-2999", http.MethodGet).body, "evicted under it: fetched again")
	require.NoError(t, os.RemoveAll(dir))
	require.NoError(t, os.WriteFile(dir, []byte("a file where the folder was"), 0o600))
	require.Equal(t, debrid.file, get(t, u, "", http.MethodGet).body)
}

// Many readers of several sessions at once, with tiny caps (constant eviction) and sessions
// ending meanwhile: every answer is right and the accounting ends at zero (run with -race).
func TestCache_ConcurrentReadersAndEviction(t *testing.T) {
	debrid := newFakeDebrid(t, 40_000)
	s, dir := cappedServer(t, 6000, 10_000)
	s.chunk = 1000
	var wg sync.WaitGroup
	for i := range 3 {
		id := "s" + strconv.Itoa(i)
		up, _ := fastUpstream(debrid.link())
		u, err := s.Register(id, up)
		require.NoError(t, err)
		for r := range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for k := range 10 {
					pos := ((r*7 + k*3) % 35) * 1000
					resp, err := http.Get(u + "&_=" + strconv.Itoa(k))
					if err == nil {
						_, _ = io.Copy(io.Discard, resp.Body)
						resp.Body.Close()
					}
					req, _ := http.NewRequest(http.MethodGet, u, nil)
					req.Header.Set("Range", "bytes="+strconv.Itoa(pos)+"-"+strconv.Itoa(pos+4999))
					resp, err = http.DefaultClient.Do(req)
					if err != nil {
						continue // the session ended
					}
					body, _ := io.ReadAll(resp.Body)
					resp.Body.Close()
					if resp.StatusCode == http.StatusPartialContent && !bytes.Equal(body, debrid.file[pos:pos+5000]) {
						t.Errorf("%s: wrong bytes at %d", id, pos)
					}
				}
			}()
		}
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.Unregister("s2")
	}()
	wg.Wait()
	s.mu.Lock()
	var live []*sessionCache
	for _, sess := range s.sessions {
		live = append(live, sess.cache)
	}
	s.mu.Unlock()
	_, total := s.cache.usage(live[0])
	require.LessOrEqual(t, total, int64(10_000))
	require.LessOrEqual(t, dirBytes(t, dir), int64(10_000)+3*4*1000, "plus at most one chunk per reader being written")
	for _, id := range []string{"s0", "s1"} {
		s.Unregister(id)
	}
	_, total = s.cache.usage(live[0])
	require.Zero(t, total)
	require.Zero(t, dirBytes(t, dir))
}

// Review of #376: a cache folder emptied under a session (Settings' "clear the transcode cache")
// left its pieces accounted and moved to the front on every lookup: ghosts that were never
// evicted and beat the pieces fetched again, so the same range was fetched again every round
// and the accounting grew past what was on disk. Now a piece whose file is gone is forgotten:
// one round fetches again, the next ones are served from disk, and the accounting is the disk.
func TestCache_EmptiedFolderForgetsItsPieces(t *testing.T) {
	debrid := newFakeDebrid(t, 20_000)
	s, dir := cappedServer(t, 0, 0)
	s.chunk = 1000
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)
	require.Equal(t, debrid.file[:10_000], get(t, u, "bytes=0-9999", http.MethodGet).body)
	require.NoError(t, os.RemoveAll(dir))

	sent0, _ := debrid.sent()
	require.Equal(t, debrid.file[:10_000], get(t, u, "bytes=0-9999", http.MethodGet).body)
	sent1, _ := debrid.sent()
	require.Equal(t, sent0+10_000, sent1, "fetched again once")
	for range 5 {
		require.Equal(t, debrid.file[:10_000], get(t, u, "bytes=0-9999", http.MethodGet).body)
	}
	sent2, _ := debrid.sent()
	require.Equal(t, sent1, sent2, "then served from disk")
	used, total := s.cache.usage(s.sessions["s1"].cache)
	require.Equal(t, int64(10_000), used)
	require.Equal(t, int64(10_000), total)
	require.Equal(t, int64(10_000), dirBytes(t, dir), "no duplicates on disk")
}

// A piece whose bytes another piece already holds isn't kept twice.
func TestCache_CommitDropsADuplicate(t *testing.T) {
	store := newCacheStore(filepath.Join(t.TempDir(), "c"), 0, 0)
	sc := store.session("s")
	write := func(start int64, n int) {
		f := sc.create(start)
		require.NotNil(t, f)
		_, err := f.Write(bytes.Repeat([]byte("x"), n))
		require.NoError(t, err)
		sc.commit(f, start, int64(n))
	}
	write(0, 1000)
	write(200, 300) // inside [0, 999]
	used, _ := store.usage(sc)
	require.Equal(t, int64(1000), used)
	require.Equal(t, int64(1000), dirBytes(t, sc.dir))
	write(500, 1000) // goes further: kept
	used, _ = store.usage(sc)
	require.Equal(t, int64(2000), used)
}
