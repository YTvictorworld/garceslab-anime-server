package torbox

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	debrid "seanime/internal/modules/debrid/contracts"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeFileListTorBox answers checkcached from a fixed cache, torrentinfo after an optional
// delay (the swarm), and mylist/requestdl for one account torrent. It counts every call.
type fakeFileListTorBox struct {
	mu         sync.Mutex
	cache      map[string]cachedItem // lowercase hash -> item
	swarm      map[string]cachedItem // what torrentinfo finds
	swarmDelay time.Duration
	account    *Torrent
	calls      map[string]int
	queries    []string // checkcached hash= parameters
	infoQuery  string
	fileIDAsk  string
}

func (f *fakeFileListTorBox) count(p string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[p]
}

func (f *fakeFileListTorBox) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		if f.calls == nil {
			f.calls = map[string]int{}
		}
		f.calls[r.URL.Path]++
		f.mu.Unlock()
		ok := func(data any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/torrents/checkcached":
			assert.Equal(t, "list", q.Get("format"))
			assert.Equal(t, "true", q.Get("list_files"))
			f.mu.Lock()
			f.queries = append(f.queries, q.Get("hash"))
			f.mu.Unlock()
			var out []cachedItem
			for _, h := range strings.Split(q.Get("hash"), ",") {
				if it, ok := f.cache[strings.ToLower(h)]; ok {
					out = append(out, it)
				}
			}
			if len(out) == 0 {
				ok(nil) // TorBox: nothing cached gives a null data
				return
			}
			ok(out)
		case "/torrents/torrentinfo":
			f.mu.Lock()
			f.infoQuery = r.URL.RawQuery
			f.mu.Unlock()
			select {
			case <-time.After(f.swarmDelay):
			case <-r.Context().Done():
				return
			}
			it, found := f.swarm[strings.ToLower(q.Get("hash"))]
			if !found {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "detail": "not found"})
				return
			}
			ok(it)
		case "/torrents/mylist":
			ok(f.account)
		case "/torrents/requestdl":
			f.mu.Lock()
			f.fileIDAsk = q.Get("file_id")
			f.mu.Unlock()
			ok("https://cdn.example/dl/file.mkv?token=signed")
		default:
			http.NotFound(w, r)
		}
	})
}

func newFileListTorBox(t *testing.T, f *fakeFileListTorBox) *TorBox {
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	logger := zerolog.Nop()
	tb := NewTorBox(&logger).(*TorBox)
	tb.baseUrl = srv.URL
	tb.apiKey = mo.Some("apikey")
	return tb
}

func seasonPackItem(hash string) cachedItem {
	return cachedItem{
		Name: "Show S01", Hash: hash, Size: 300,
		Files: []cachedItemFile{
			{ID: 0, Name: "Show S01/Show - 01.mkv", Size: 100, ShortName: "Show - 01.mkv"},
			{ID: 1, Name: "Show S01/Show - 02.mkv", Size: 110, ShortName: "Show - 02.mkv"},
			{ID: 2, Name: "Show S01/Show - 03.mkv", Size: 120, ShortName: "Show - 03.mkv"},
		},
	}
}

// A cached torrent's file list comes from the batched cache check: GetTorrentInfo for every
// candidate is answered from memory, with no torrentinfo (swarm) lookup.
func TestGetTorrentInfo_CachedUsesBatchedCheckNoSwarmLookup(t *testing.T) {
	f := &fakeFileListTorBox{cache: map[string]cachedItem{
		"aaa": seasonPackItem("aaa"),
		"bbb": seasonPackItem("bbb"),
	}}
	tb := newFileListTorBox(t, f)

	avail := tb.GetInstantAvailability([]string{"aaa", "BBB", "ccc"})
	require.Len(t, avail, 2)
	assert.Contains(t, avail, "BBB", "keyed by the hash as the caller gave it")
	assert.NotContains(t, avail, "ccc")
	assert.Equal(t, []string{"aaa,BBB,ccc"}, f.queries, "one batched call")

	for _, h := range []string{"aaa", "BBB", "aaa"} {
		info, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: h})
		require.NoError(t, err)
		require.Len(t, info.Files, 3)
		assert.Equal(t, "Show S01/Show - 02.mkv", info.Files[1].ID)
		assert.Equal(t, "Show - 02.mkv", info.Files[1].Name)
		assert.Equal(t, "/Show S01/Show - 02.mkv", info.Files[1].Path)
		assert.Equal(t, int64(110), info.Files[1].Size)
	}
	assert.Equal(t, 1, f.count("/torrents/checkcached"), "answered from memory")
	assert.Zero(t, f.count("/torrents/torrentinfo"))
}

// Without an earlier availability check, one checkcached call answers (still no swarm).
func TestGetTorrentInfo_CachedWithoutPriorCheck(t *testing.T) {
	f := &fakeFileListTorBox{cache: map[string]cachedItem{"aaa": seasonPackItem("aaa")}}
	tb := newFileListTorBox(t, f)

	info, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "AAA"})
	require.NoError(t, err)
	assert.Len(t, info.Files, 3)
	_, err = tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "aaa"})
	require.NoError(t, err)
	assert.Equal(t, 1, f.count("/torrents/checkcached"))
	assert.Zero(t, f.count("/torrents/torrentinfo"))
}

// A hash TorBox has no cache for falls back to torrentinfo, with a short swarm timeout and
// TorBox's own lookup cache; its answer is remembered.
func TestGetTorrentInfo_CacheMissFallsBackToSwarm(t *testing.T) {
	f := &fakeFileListTorBox{
		cache: map[string]cachedItem{},
		swarm: map[string]cachedItem{"ddd": seasonPackItem("ddd")},
	}
	tb := newFileListTorBox(t, f)

	info, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "ddd"})
	require.NoError(t, err)
	assert.Len(t, info.Files, 3)
	assert.Equal(t, 1, f.count("/torrents/torrentinfo"))
	assert.Contains(t, f.infoQuery, "timeout=8")
	assert.Contains(t, f.infoQuery, "use_cache_lookup=true")

	_, err = tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "ddd"})
	require.NoError(t, err)
	assert.Equal(t, 1, f.count("/torrents/torrentinfo"), "remembered")
	assert.Equal(t, 1, f.count("/torrents/checkcached"), "the miss is remembered too")
}

// A swarm lookup that hangs gives up after torrentInfoTimeout instead of the HTTP client's 30 s.
func TestGetTorrentInfo_SwarmFallbackTimesOut(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the fallback timeout")
	}
	f := &fakeFileListTorBox{cache: map[string]cachedItem{}, swarmDelay: time.Minute}
	tb := newFileListTorBox(t, f)

	start := time.Now()
	_, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "eee"})
	elapsed := time.Since(start)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
	assert.NotContains(t, err.Error(), "apikey")
	assert.Less(t, elapsed, torrentInfoTimeout+2*time.Second)
	assert.GreaterOrEqual(t, elapsed, torrentInfoTimeout-time.Second)
}

// The file chosen from the cache's list is mapped to TorBox's file id of the added torrent by
// path, even when mylist orders the files differently and base names repeat across folders.
func TestDownloadUrl_MapsFileByPathNotPosition(t *testing.T) {
	item := cachedItem{
		Name: "Show", Hash: "fff", Size: 400,
		Files: []cachedItemFile{
			{ID: 0, Name: "Show/Season 1/01.mkv", Size: 100, ShortName: "01.mkv"},
			{ID: 1, Name: "Show/Season 2/01.mkv", Size: 200, ShortName: "01.mkv"},
		},
	}
	f := &fakeFileListTorBox{
		cache: map[string]cachedItem{"fff": item},
		// mylist: other order, other ids
		account: &Torrent{ID: 9, Hash: "fff", DownloadPresent: true, Files: []*File{
			{ID: 31, Name: "Show/Season 2/01.mkv", Size: 200, ShortName: "01.mkv"},
			{ID: 30, Name: "Show/Season 1/01.mkv", Size: 100, ShortName: "01.mkv"},
		}},
	}
	tb := newFileListTorBox(t, f)

	info, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "fff"})
	require.NoError(t, err)
	season2 := info.Files[1]
	require.Equal(t, "Show/Season 2/01.mkv", season2.ID)

	_, err = tb.GetTorrentDownloadUrl(debrid.DownloadTorrentOptions{ID: "9", FileId: season2.ID})
	require.NoError(t, err)
	assert.Equal(t, "31", f.fileIDAsk)

	_, err = tb.GetTorrentDownloadUrl(debrid.DownloadTorrentOptions{ID: "9", FileId: info.Files[0].ID})
	require.NoError(t, err)
	assert.Equal(t, "30", f.fileIDAsk)
}

func TestMatchFile(t *testing.T) {
	logger := zerolog.Nop()
	tb := NewTorBox(&logger).(*TorBox)
	tb.fileLists().put("hhh", toDebridTorrentInfo(&TorrentInfo{Hash: "hhh", Files: []*TorrentInfoFile{
		{Name: "A/x/ep.mkv", Size: 5},
		{Name: "A/y/ep.mkv", Size: 7},
	}}))
	tr := &Torrent{Hash: "HHH", Files: []*File{
		{ID: 1, Name: "A/y/ep.mkv", Size: 7, ShortName: "ep.mkv"},
		{ID: 2, Name: "A/x/ep.mkv", Size: 5, ShortName: "ep.mkv"},
		{ID: 3, Name: "A/other.mkv", Size: 9, ShortName: "other.mkv"},
	}}
	tests := []struct {
		fileId string
		want   int
	}{
		{"A/x/ep.mkv", 2},      // exact path
		{"/A/x/ep.mkv", 2},     // leading slash
		{"x/ep.mkv", 2},        // without the root folder
		{"Root/A/x/ep.mkv", 2}, // with an extra root folder
		{"other.mkv", 3},       // base name (older callers)
		{"A/z/other.mkv", 3},   // path unknown to mylist: base name
		{"missing.mkv", 0},     // nothing
	}
	for _, tt := range tests {
		got := tb.matchFile(tr, tt.fileId)
		if tt.want == 0 {
			assert.Nil(t, got, tt.fileId)
			continue
		}
		require.NotNil(t, got, tt.fileId)
		assert.Equal(t, tt.want, got.ID, tt.fileId)
	}
}

// Base names that repeat are told apart by the size the cached list gives the file id.
func TestMatchFile_SameNameUsesSize(t *testing.T) {
	logger := zerolog.Nop()
	tb := NewTorBox(&logger).(*TorBox)
	tb.fileLists().put("iii", toDebridTorrentInfo(&TorrentInfo{Hash: "iii", Files: []*TorrentInfoFile{
		{Name: "ep.mkv", Size: 7},
	}}))
	tr := &Torrent{Hash: "iii", Files: []*File{
		{ID: 1, Name: "Q/a/ep.mkv", Size: 5, ShortName: "ep.mkv"},
		{ID: 2, Name: "Q/b/ep.mkv", Size: 7, ShortName: "ep.mkv"},
	}}
	got := tb.matchFile(tr, "ep.mkv")
	require.NotNil(t, got)
	assert.Equal(t, 2, got.ID)
}

func TestFileListCache_TTL(t *testing.T) {
	c := newFileListCache()
	now := time.Now()
	c.now = func() time.Time { return now }
	c.put("a", &debrid.TorrentInfo{Files: []*debrid.TorrentItemFile{{ID: "x"}}})
	c.put("b", nil)

	_, ok := c.get("A")
	assert.True(t, ok)
	info, ok := c.get("b")
	assert.True(t, ok)
	assert.Nil(t, info)

	now = now.Add(fileListMissTTL + time.Second)
	_, ok = c.get("b")
	assert.False(t, ok, "misses expire first")
	_, ok = c.get("a")
	assert.True(t, ok)

	now = now.Add(fileListTTL)
	_, ok = c.get("a")
	assert.False(t, ok)
}

// The cache returns copies: a caller can't change what the next caller gets.
func TestFileListCache_ReturnsCopies(t *testing.T) {
	c := newFileListCache()
	c.put("a", &debrid.TorrentInfo{Files: []*debrid.TorrentItemFile{{ID: "x"}}})
	got, _ := c.get("a")
	got.Files[0].ID = "changed"
	again, _ := c.get("a")
	assert.Equal(t, "x", again.Files[0].ID)
}
