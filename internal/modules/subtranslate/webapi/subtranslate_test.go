package webapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/infrastructure/files"
	"seanime/internal/modules/subtranslate/infrastructure/llm"
	"seanime/internal/modules/subtranslate/infrastructure/sqlite"
	"seanime/internal/modules/subtranslate/webapi"
)

type ext struct{ tracks map[string][]domain.Track }

func (x ext) Tracks(_ context.Context, f domain.FileRef) (application.FileTracks, error) {
	t, ok := x.tracks[f.InfoHash]
	if !ok {
		return application.FileTracks{}, fmt.Errorf("no file")
	}
	return application.FileTracks{Tracks: t, Headers: map[int]string{}}, nil
}

func (x ext) Lines(_ context.Context, _ domain.FileRef, _ int, _ time.Duration, emit func([]domain.Line) error) error {
	var ls []domain.Line
	for i := 0; i < 12; i++ {
		s := time.Duration(i) * 3 * time.Second
		ls = append(ls, domain.Line{ReadOrder: i, Start: s, End: s + 2*time.Second, Text: fmt.Sprintf("Where were you yesterday, friend number %d?", i)})
	}
	return emit(ls)
}

type events struct {
	mu   sync.Mutex
	sent []string
}

func (e *events) SendTo(client, event string, _ any) {
	e.mu.Lock()
	e.sent = append(e.sent, client)
	e.mu.Unlock()
}

func setup(t *testing.T) (*echo.Echo, *application.Service) {
	t.Helper()
	dir := t.TempDir()
	store, err := sqlite.Open(context.Background(), dir)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	st := application.DefaultSettings()
	st.Enabled, st.APIKey = true, "very-secret"
	require.NoError(t, store.SaveSettings(context.Background(), st))
	fake := &llm.Fake{ModelNames: []string{"equilibrado"}}
	x := ext{tracks: map[string][]domain.Track{
		"en": {{Number: 3, Codec: domain.CodecSRT, Languages: []string{"en"}}},
		"es": {{Number: 3, Codec: domain.CodecSRT, Languages: []string{"es"}}},
		"pg": {{Number: 3, Codec: "S_HDMV/PGS", Languages: []string{"en"}}},
	}}
	svc := application.New(application.Deps{Store: store, Files: files.New(dir), Extractor: x, NewLLM: func(string, string) application.LLM { return fake },
		Events: &events{}, Log: zerolog.Nop()})
	require.NoError(t, svc.Start(context.Background()))
	t.Cleanup(func() { svc.Stop(context.Background()) })
	require.Eventually(t, func() bool { return svc.Info(context.Background()).Online }, 5*time.Second, 5*time.Millisecond)
	e := echo.New()
	g := e.Group("/api/v1", func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			c.SetRequest(c.Request().WithContext(profiles.WithProfile(c.Request().Context(), &profiles.Profile{ID: 1})))
			return next(c)
		}
	})
	webapi.NewHandler(svc, nil).Routes(g)
	return e, svc
}

func call(e *echo.Echo, method, path, body string) (int, map[string]any) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Seanime-Client-Id", "tv1")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestCreateJobAnswers(t *testing.T) {
	e, _ := setup(t)
	code, out := call(e, http.MethodPost, "/api/v1/subtranslate/jobs", `{"provider":"torbox","infoHash":"es","fileId":"1","mediaId":1,"episode":1}`)
	require.Equal(t, http.StatusConflict, code)
	require.Equal(t, "HAS_SPANISH", out["errorCode"])
	code, out = call(e, http.MethodPost, "/api/v1/subtranslate/jobs", `{"provider":"torbox","infoHash":"pg","fileId":"1"}`)
	require.Equal(t, http.StatusUnprocessableEntity, code)
	require.Equal(t, "NO_SOURCE", out["errorCode"])
	code, _ = call(e, http.MethodPost, "/api/v1/subtranslate/jobs", `{"provider":"torbox"}`)
	require.Equal(t, http.StatusBadRequest, code)

	code, out = call(e, http.MethodPost, "/api/v1/subtranslate/jobs", `{"provider":"torbox","infoHash":"en","fileId":"1","mediaId":1,"episode":2,"reason":"playing","position":0}`)
	require.Equal(t, http.StatusOK, code, "%v", out)
	data := out["data"].(map[string]any)
	id := data["jobId"].(string)
	require.Equal(t, float64(domain.TrackNumber), data["track"].(map[string]any)["number"])
	require.Eventually(t, func() bool {
		_, o := call(e, http.MethodGet, "/api/v1/subtranslate/jobs/"+id, "")
		return o["data"].(map[string]any)["state"] == "ready"
	}, 5*time.Second, 5*time.Millisecond)
	code, out = call(e, http.MethodGet, "/api/v1/subtranslate/jobs/"+id+"/lines?since=0", "")
	require.Equal(t, http.StatusOK, code)
	lines := out["data"].(map[string]any)
	require.Len(t, lines["lines"], 12)
	seq := int(lines["seq"].(float64))
	_, out = call(e, http.MethodGet, fmt.Sprintf("/api/v1/subtranslate/jobs/%s/lines?since=%d", id, seq), "")
	require.Empty(t, out["data"].(map[string]any)["lines"])

	req := httptest.NewRequest(http.MethodGet, "/api/v1/subtranslate/jobs/"+id+"/file", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Disposition"), ".srt")

	code, _ = call(e, http.MethodGet, "/api/v1/subtranslate/jobs/../../etc/lines", "")
	require.NotEqual(t, http.StatusOK, code)
	code, _ = call(e, http.MethodGet, "/api/v1/subtranslate/jobs/0123456789abcdef", "")
	require.Equal(t, http.StatusNotFound, code)
}

func TestSettingsNeverReturnTheKey(t *testing.T) {
	e, _ := setup(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/subtranslate/settings", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.NotContains(t, rec.Body.String(), "very-secret")
	require.Contains(t, rec.Body.String(), `"apiKeyConfigured":true`)
	code, out := call(e, http.MethodPatch, "/api/v1/subtranslate/settings", `{"url":"http://other:8080/v1"}`)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, false, out["data"].(map[string]any)["apiKeyConfigured"], "a new URL without a new key drops the key")
	code, _ = call(e, http.MethodPatch, "/api/v1/subtranslate/settings", `{"url":"file:///etc/passwd"}`)
	require.Equal(t, http.StatusBadRequest, code)
}

// Review round 2: an unknown preset is refused (each one would be another full translation).
func TestUnknownPresetIsRefused(t *testing.T) {
	e, _ := setup(t)
	code, out := call(e, http.MethodPost, "/api/v1/subtranslate/jobs", `{"provider":"torbox","infoHash":"en","fileId":"1","preset":"zzz"}`)
	require.Equal(t, http.StatusBadRequest, code)
	require.Equal(t, "BAD_PRESET", out["errorCode"])
}
