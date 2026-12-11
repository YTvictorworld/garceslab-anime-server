package webapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"seanime/internal/modules/episodetags/contracts"
	"seanime/internal/modules/episodetags/domain"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
)

type fakeService struct {
	got  []int
	resp contracts.Response
}

func (s *fakeService) ForMedia(ctx context.Context, mediaID int) contracts.Response {
	s.got = append(s.got, mediaID)
	return s.resp
}

func serve(t *testing.T, h *Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	e := echo.New()
	e.GET("/api/v1/anime/episode-tags/:id", h.HandleGetAnimeEpisodeTags)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// The answers are byte for byte what the legacy handler wrote (internal/handlers, before S-08):
// the web and the TV app parse them.
func TestGetAnimeEpisodeTagsAnswers(t *testing.T) {
	svc := &fakeService{resp: contracts.Response{
		Status:      contracts.StatusReady,
		MalID:       269,
		Episodes:    map[string]domain.Kind{"1": domain.KindCanon, "33": domain.KindFiller},
		HasNonCanon: true,
		FetchedAt:   "2026-11-01T12:00:00Z",
		Source:      "tenrai",
	}}
	rec := serve(t, NewHandler(svc), "/api/v1/anime/episode-tags/21")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get(echo.HeaderContentType))
	assert.Equal(t, `{"data":{"status":"ready","malId":269,"episodes":{"1":"canon","33":"filler"},"hasNonCanon":true,"fetchedAt":"2026-11-01T12:00:00Z","source":"tenrai"}}`+"\n", rec.Body.String())
	assert.Equal(t, []int{21}, svc.got)

	svc.resp = contracts.Response{Status: contracts.StatusUnavailable, Episodes: map[string]domain.Kind{}}
	rec = serve(t, NewHandler(svc), "/api/v1/anime/episode-tags/5")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, `{"data":{"status":"unavailable","malId":0,"episodes":{},"hasNonCanon":false}}`+"\n", rec.Body.String())
}

func TestGetAnimeEpisodeTagsBadID(t *testing.T) {
	svc := &fakeService{}
	rec := serve(t, NewHandler(svc), "/api/v1/anime/episode-tags/abc")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Equal(t, `{"error":"strconv.Atoi: parsing \"abc\": invalid syntax"}`+"\n", rec.Body.String())
	assert.Empty(t, svc.got, "the service isn't asked")
}
