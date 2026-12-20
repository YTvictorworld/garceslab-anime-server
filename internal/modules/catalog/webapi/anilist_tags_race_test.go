package webapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/host/legacyapp"
	"seanime/internal/util/result"
	"sync"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

// The AniList tag lists the handlers keep between requests were plain variables: requests read
// and wrote them from many goroutines at once, and an AniList refresh cleared them from yet
// another one. Run with -race: the test failed on the old code with "DATA RACE". They are fields
// of the handler now.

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
	h := NewHandler(Deps{App: legacyapp.New(&core.App{OnRefreshAnilistCollectionFuncs: refreshFuncs})})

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
