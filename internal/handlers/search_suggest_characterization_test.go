package handlers

// Characterization test of GET /api/v1/search/suggest (the local title index) before the title
// index moves into its own module (refactor step S-09, PR 1 of the grouped refactor). It locks
// the exact answers, including the limits, the empty list without an index, and that the route
// is public (no profile needed even when profiles are enforced).

import (
	"net/url"
	"os"
	"path/filepath"
	"seanime/internal/modules/titleindex"
	titlewebapi "seanime/internal/modules/titleindex/webapi"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const suggestSampleDB = `{
  "$schema": "x", "license": {"name": "ODbL"}, "repository": "r", "lastUpdate": "2026-07-04",
  "data": [
    {"sources": ["https://anilist.co/anime/269", "https://myanimelist.net/anime/269"],
     "title": "Bleach", "type": "TV", "episodes": 366, "animeSeason": {"season": "FALL", "year": 2004},
     "picture": "https://cdn.example/bleach.jpg", "thumbnail": "https://cdn.example/bleacht.jpg",
     "synonyms": ["BLEACH", "Bleach: Sennen Kessen"], "score": {"arithmeticMean": 7.9}},
    {"sources": ["https://anilist.co/anime/116674"],
     "title": "Bleach: Sennen Kessen-hen", "type": "TV", "episodes": 13, "animeSeason": {"year": 2022},
     "synonyms": ["Bleach: Thousand-Year Blood War"], "score": {"arithmeticMean": 9.0}},
    {"sources": ["https://anilist.co/anime/1020"],
     "title": "Bleach Movie 1: Memories of Nobody", "type": "MOVIE", "animeSeason": {"year": 2006}, "synonyms": []},
    {"sources": ["https://anilist.co/anime/34"],
     "title": "Blend S", "type": "TV", "animeSeason": {"year": 2017}, "synonyms": ["Blend-S"]},
    {"sources": ["https://anilist.co/anime/16498"],
     "title": "Shingeki no Kyojin", "type": "TV", "animeSeason": {"year": 2013},
     "synonyms": ["Attack on Titan", "AoT"]}
  ]
}`

// writeSuggestIndex writes the sample database where the title index caches its download, so the
// manager loads it at start without any network.
func writeSuggestIndex(t *testing.T, dir string) {
	t.Helper()
	enc, err := zstd.NewWriter(nil)
	require.NoError(t, err)
	data := enc.EncodeAll([]byte(suggestSampleDB), nil)
	require.NoError(t, enc.Close())
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, titleindex.FileName), data, 0o644))
}

// newSuggestTitleIndex starts a title index on the sample database (offline: never downloads)
// and waits until it is loaded.
func newSuggestTitleIndex(t *testing.T) *titleindex.Manager {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "title-index")
	writeSuggestIndex(t, dir)
	logger := zerolog.Nop()
	m := titleindex.NewManager(titleindex.Options{Dir: dir, Logger: &logger, IsOffline: func() bool { return true }})
	m.Start()
	t.Cleanup(m.Stop)
	require.Eventually(t, func() bool { return m.Index() != nil }, 5*time.Second, 5*time.Millisecond)
	return m
}

func TestCharacterizationSearchSuggestEndpoint(t *testing.T) {
	env, _ := newM2Env(t) // profiles enforced: the route must stay public
	r := &charRecorder{env: env}

	// No title index (disabled): an empty list.
	env.mountModules(titlewebapi.NewHandler(nil).Routes)
	r.do("GET", "/api/v1/search/suggest?q=bleach", "tv", "", nil)

	env.mountModules(titlewebapi.NewHandler(newSuggestTitleIndex(t)).Routes)
	r.do("GET", "/api/v1/search/suggest?q=bleach", "tv", "", nil)
	r.do("GET", "/api/v1/search/suggest?q=BLEACH&limit=2", "tv", "", nil)
	r.do("GET", "/api/v1/search/suggest?q=bl&limit=0", "tv", "", nil)
	r.do("GET", "/api/v1/search/suggest?q=bl&limit=99", "tv", "", nil)
	r.do("GET", "/api/v1/search/suggest?q=bl&limit=abc", "tv", "", nil)
	r.do("GET", "/api/v1/search/suggest?q=attack%20on", "tv", "", nil)
	r.do("GET", "/api/v1/search/suggest?q=thousand", "tv", "", nil)
	r.do("GET", "/api/v1/search/suggest?q=%20%20", "tv", "", nil)
	r.do("GET", "/api/v1/search/suggest", "tv", "", nil)
	r.do("GET", "/api/v1/search/suggest?q=zzzz", "tv", "", nil)
	long := ""
	for range 30 {
		long += "bleach " // 210 characters: cut to 100
	}
	r.do("GET", "/api/v1/search/suggest?q="+url.QueryEscape(long), "tv", "", nil)

	r.check(t, "search_suggest_characterization.golden")
}
