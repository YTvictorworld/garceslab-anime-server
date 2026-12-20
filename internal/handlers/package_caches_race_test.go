package handlers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"seanime/internal/core"
	"seanime/internal/util/result"
	"strings"
	"sync"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// The caches the handlers keep between requests (the AniList tag lists, the API docs, the newest
// log file name) were plain variables: requests read and wrote them from many goroutines at once,
// and an AniList refresh cleared the tag lists from yet another one. Run with -race: each test
// fails on the old code with "DATA RACE".

func serveConcurrently(t *testing.T, n int, fn func(i int)) {
	t.Helper()
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			fn(i)
		}(i)
	}
	wg.Wait()
}

func newCacheRaceContext(method, target string, body io.Reader) (echo.Context, *httptest.ResponseRecorder) {
	e := echo.New()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, body)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return e.NewContext(req, rec), rec
}

// The anime and manga tag lists: requests read them while an AniList refresh clears them.
func TestTagListCachesAreSafeForConcurrentRequests(t *testing.T) {
	refreshFuncs := result.NewMap[string, func()]()
	h := &Handler{App: &core.App{OnRefreshAnilistCollectionFuncs: refreshFuncs}}

	serveConcurrently(t, 40, func(i int) {
		switch i % 4 {
		case 0:
			c, rec := newCacheRaceContext(http.MethodGet, "/api/v1/anilist/collection/raw/tags", nil)
			require.NoError(t, h.HandleGetRawAnimeCollectionTags(c))
			require.Equal(t, http.StatusOK, rec.Code)
		case 1:
			c, rec := newCacheRaceContext(http.MethodGet, "/api/v1/manga/anilist/collection/raw/tags", nil)
			require.NoError(t, h.HandleGetRawAnilistMangaCollectionTags(c))
			require.Equal(t, http.StatusOK, rec.Code)
		default:
			// An AniList refresh runs every registered callback.
			refreshFuncs.Range(func(_ string, f func()) bool {
				f()
				return true
			})
		}
	})
}

// fakeDocsTransport answers the API docs download with a small handlers.json.
type fakeDocsTransport struct{}

func (fakeDocsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body := `[{"name":"HandleGetStatus","filename":"status.go","api":{"endpoint":"/api/v1/status"}},` +
		`{"name":"HandleGetTheme","filename":"theme.go","api":{"endpoint":"/api/v1/theme"}}]`
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

// The API docs: the first requests download and group them while others read the cached groups.
func TestDocsCacheIsSafeForConcurrentRequests(t *testing.T) {
	prev := http.DefaultTransport
	http.DefaultTransport = fakeDocsTransport{}
	t.Cleanup(func() { http.DefaultTransport = prev })

	h := &Handler{App: &core.App{}}
	serveConcurrently(t, 20, func(int) {
		c, rec := newCacheRaceContext(http.MethodGet, "/api/v1/internal/docs", nil)
		require.NoError(t, h.HandleGetDocs(c))
		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Body.String(), "status.go")
	})
}

// The newest log file name: listing the logs writes it while deleting logs reads it.
func TestNewestLogFilenameIsSafeForConcurrentRequests(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"seanime-2026-12-01.log", "seanime-2026-12-02.log", "other.log"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("line\n"), 0o600))
	}
	logger := zerolog.Nop()
	cfg := &core.Config{}
	cfg.Logs.Dir = dir
	h := &Handler{App: &core.App{Config: cfg, Logger: &logger}}

	serveConcurrently(t, 40, func(i int) {
		if i%2 == 0 {
			c, rec := newCacheRaceContext(http.MethodGet, "/api/v1/logs/filenames", nil)
			require.NoError(t, h.HandleGetLogFilenames(c))
			require.Equal(t, http.StatusOK, rec.Code)
			return
		}
		// Deleting a log that doesn't exist reads the newest name and changes nothing.
		c, rec := newCacheRaceContext(http.MethodDelete, "/api/v1/logs", strings.NewReader(`{"filenames":["missing.log"]}`))
		require.NoError(t, h.HandleDeleteLogs(c))
		require.Equal(t, http.StatusOK, rec.Code)
	})
	// The newest log is still protected from deletion.
	_ = h.HandleGetLogFilenames(func() echo.Context { c, _ := newCacheRaceContext(http.MethodGet, "/", nil); return c }())
	c, rec := newCacheRaceContext(http.MethodDelete, "/api/v1/logs", strings.NewReader(`{"filenames":["seanime-2026-12-02.log"]}`))
	require.NoError(t, h.HandleDeleteLogs(c))
	require.Contains(t, rec.Body.String(), "cannot delete the newest log file")
}
