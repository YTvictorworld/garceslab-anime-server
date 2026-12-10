package episodetags

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The whole module through its route, as internal/host mounts it: the handler, the use cases,
// the providers (a fake Jikan v4 server named in Config.Providers) and the disk.

type catalogFunc func(ctx context.Context, mediaID int) (int, string, error)

func (f catalogFunc) MalID(ctx context.Context, mediaID int) (int, string, error) {
	return f(ctx, mediaID)
}

// bleachOnMAL is a catalog with one anime: AniList 269 is MAL 269, finished.
func bleachOnMAL(calls *atomic.Int32) catalogFunc {
	return func(ctx context.Context, mediaID int) (int, string, error) {
		calls.Add(1)
		if mediaID == 269 {
			return 269, "FINISHED", nil
		}
		return 0, "", nil
	}
}

// fakeJikan serves MAL 269 with 3 episodes, the second one filler, in the Jikan v4 shape.
func fakeJikan(t *testing.T, requests *atomic.Int32) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/anime/269/episodes" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"pagination":{"last_visible_page":1,"has_next_page":false},"data":[`+
			`{"mal_id":1,"filler":false,"recap":false},{"mal_id":2,"filler":true,"recap":false},{"mal_id":3,"filler":false,"recap":false}]}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func mount(t *testing.T, m *Module) *echo.Echo {
	t.Helper()
	e := echo.New()
	m.Routes(e.Group("/api").Group("/v1"))
	require.NoError(t, m.Start(context.Background()))
	t.Cleanup(func() { require.NoError(t, m.Stop(context.Background())) })
	return e
}

func get(e *echo.Echo, path string) (int, string) {
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

func TestModuleServesTagsFromTheProvidersAndTheDisk(t *testing.T) {
	var jikanRequests, catalogCalls atomic.Int32
	cfg := Config{Providers: []string{"jikan4=" + fakeJikan(t, &jikanRequests)}}
	dataDir := t.TempDir()
	deps := Deps{Logger: zerolog.Nop(), Config: cfg, DataDir: dataDir, IsOffline: func() bool { return false }, Catalog: bleachOnMAL(&catalogCalls)}

	m := New(deps)
	assert.Equal(t, "episodetags", m.Name())
	assert.NotNil(t, m.Service())
	e := mount(t, m)

	code, body := get(e, "/api/v1/anime/episode-tags/269")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, `{"data":{"status":"pending","malId":269,"episodes":{},"hasNonCanon":false}}`+"\n", body)

	var answer struct {
		Data struct {
			Status      string            `json:"status"`
			MalID       int               `json:"malId"`
			Episodes    map[string]string `json:"episodes"`
			HasNonCanon bool              `json:"hasNonCanon"`
			FetchedAt   string            `json:"fetchedAt"`
			Source      string            `json:"source"`
		} `json:"data"`
	}
	deadline := time.Now().Add(5 * time.Second)
	for answer.Data.Status != "ready" {
		require.True(t, time.Now().Before(deadline), "no tags within 5 s: %s", body)
		time.Sleep(10 * time.Millisecond)
		_, body = get(e, "/api/v1/anime/episode-tags/269")
		require.NoError(t, json.Unmarshal([]byte(body), &answer))
	}
	assert.Equal(t, 269, answer.Data.MalID)
	assert.Equal(t, map[string]string{"1": "canon", "2": "filler", "3": "canon"}, answer.Data.Episodes)
	assert.True(t, answer.Data.HasNonCanon)
	assert.NotEmpty(t, answer.Data.FetchedAt)
	assert.Contains(t, answer.Data.Source, "http://127.0.0.1")

	// Saved where earlier versions kept it.
	_, err := os.Stat(filepath.Join(dataDir, "episode-tags", "269.json"))
	require.NoError(t, err)

	// No MAL id: unavailable. Not a number: the same error answer as before.
	code, body = get(e, "/api/v1/anime/episode-tags/5")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, `{"data":{"status":"unavailable","malId":0,"episodes":{},"hasNonCanon":false}}`+"\n", body)
	code, body = get(e, "/api/v1/anime/episode-tags/x")
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.Equal(t, `{"error":"strconv.Atoi: parsing \"x\": invalid syntax"}`+"\n", body)

	// After a restart the tags come from the disk, without asking the providers.
	before := jikanRequests.Load()
	e2 := mount(t, New(deps))
	_, body = get(e2, "/api/v1/anime/episode-tags/269")
	assert.Contains(t, body, `"status":"ready"`)
	assert.Equal(t, before, jikanRequests.Load())
}

func TestModuleWarnsAboutUnknownProviders(t *testing.T) {
	var logs bytes.Buffer
	New(Deps{Logger: zerolog.New(&logs), Config: Config{Providers: []string{"tenrai", "nope"}}, DataDir: t.TempDir(),
		IsOffline: func() bool { return false }, Catalog: bleachOnMAL(new(atomic.Int32))})
	assert.Contains(t, logs.String(), `"skipped":["nope"]`)
	assert.Contains(t, logs.String(), `"message":"episodetags: Unknown entries in SEANIME_EPISODE_TAGS_PROVIDERS"`)
}

func TestModuleDisabled(t *testing.T) {
	var jikanRequests, catalogCalls atomic.Int32
	cfg := Config{Disabled: true, Providers: []string{"jikan4=" + fakeJikan(t, &jikanRequests)}}
	var logs bytes.Buffer
	e := mount(t, New(Deps{Logger: zerolog.New(&logs), Config: cfg, DataDir: t.TempDir(), IsOffline: func() bool { return false }, Catalog: bleachOnMAL(&catalogCalls)}))
	assert.Contains(t, logs.String(), `"module":"episodetags"`)
	assert.Contains(t, logs.String(), `"message":"episodetags: Disabled, episode cards show no canon/filler tags"`)

	code, body := get(e, "/api/v1/anime/episode-tags/269")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, `{"data":{"status":"unavailable","malId":0,"episodes":{},"hasNonCanon":false}}`+"\n", body)
	assert.Equal(t, int32(0), catalogCalls.Load())
	assert.Equal(t, int32(0), jikanRequests.Load())
}
