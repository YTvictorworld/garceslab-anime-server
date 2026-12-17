package alldebrid

// Characterization tests (refactor step S-13): how the AllDebrid adapter builds its requests and
// maps AllDebrid's answers today. A fake API on httptest; no real AllDebrid, no real key.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"seanime/internal/constants"
	debrid "seanime/internal/modules/debrid/contracts"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testKey = "test-key"

type seenRequest struct {
	method, path, rawQuery, auth, userAgent string
	body                                    string
}

func newFake(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) (*AllDebrid, func() []seenRequest) {
	t.Helper()
	var mu sync.Mutex
	var seen []seenRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, seenRequest{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("User-Agent"), string(b)})
		mu.Unlock()
		handle(w, r)
	}))
	t.Cleanup(srv.Close)
	logger := zerolog.Nop()
	a := NewAllDebrid(&logger).(*AllDebrid)
	a.baseUrl = srv.URL
	return a, func() []seenRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]seenRequest(nil), seen...)
	}
}

func success(w http.ResponseWriter, data any) {
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": data})
}

func TestGetSettings(t *testing.T) {
	a, _ := newFake(t, nil)
	assert.Equal(t, debrid.Settings{ID: "alldebrid", Name: "AllDebrid"}, a.GetSettings())
}

func TestAuthenticate_ChecksTheKey(t *testing.T) {
	a, seen := newFake(t, func(w http.ResponseWriter, _ *http.Request) { success(w, map[string]any{"user": map[string]any{}}) })
	require.NoError(t, a.Authenticate(testKey))

	reqs := seen()
	require.Len(t, reqs, 1)
	assert.Equal(t, "GET", reqs[0].method)
	assert.Equal(t, "/user", reqs[0].path)
	assert.Equal(t, "agent=Seanime", reqs[0].rawQuery)
	assert.Equal(t, "Bearer "+testKey, reqs[0].auth)
	assert.Equal(t, "Seanime/"+constants.Version, reqs[0].userAgent)
}

func TestAuthenticate_Errors(t *testing.T) {
	t.Run("api error", func(t *testing.T) {
		a, _ := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "error", "error": map[string]any{"code": "AUTH_BAD_APIKEY", "message": "The auth apikey is invalid"}})
		})
		err := a.Authenticate(testKey)
		require.Error(t, err)
		assert.Equal(t, "api returned error: The auth apikey is invalid", err.Error())
	})
	t.Run("http status", func(t *testing.T) {
		a, _ := newFake(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
		err := a.Authenticate(testKey)
		require.Error(t, err)
		assert.Equal(t, "api request failed with status: 401 Unauthorized", err.Error())
	})
}

func TestNotAuthenticated(t *testing.T) {
	a, seen := newFake(t, nil)
	_, err := a.GetTorrents()
	assert.ErrorIs(t, err, debrid.ErrNotAuthenticated)
	assert.Empty(t, seen())
}

func TestGetTorrents_MapsAndSortsByIdDescending(t *testing.T) {
	a, seen := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user" {
			success(w, nil)
			return
		}
		success(w, map[string]any{"magnets": []map[string]any{
			{"id": 101, "filename": "Older", "hash": "aaa", "size": 1000, "downloaded": 250, "statusCode": 1, "status": "Downloading", "seeders": 4, "downloadSpeed": 2048, "uploadDate": 1767225600},
			{"id": 205, "filename": "Done", "hash": "bbb", "size": 2048, "statusCode": 4, "status": "Ready", "uploadDate": 0},
			{"id": 99, "filename": "Small id", "statusCode": 2},
		}})
	})
	require.NoError(t, a.Authenticate(testKey))

	got, err := a.GetTorrents()
	require.NoError(t, err)
	require.Len(t, got, 3)
	// Sorted by id as text, descending: "99" comes before "205".
	assert.Equal(t, []string{"99", "205", "101"}, []string{got[0].ID, got[1].ID, got[2].ID})
	got = got[1:]
	assert.Equal(t, &debrid.TorrentItem{
		ID: "205", Name: "Done", Hash: "bbb", Size: 2048, FormattedSize: "2.0 KiB", CompletionPercentage: 100,
		Status: debrid.TorrentItemStatusCompleted, AddedAt: "", Speed: "0 KiB/s", IsReady: true,
	}, got[0])
	assert.Equal(t, "101", got[1].ID)
	assert.Equal(t, 25, got[1].CompletionPercentage)
	assert.Equal(t, debrid.TorrentItemStatusDownloading, got[1].Status)
	assert.Equal(t, 4, got[1].Seeders)
	assert.False(t, got[1].IsReady)
	assert.NotEmpty(t, got[1].AddedAt)

	reqs := seen()
	assert.Equal(t, "POST", reqs[1].method)
	assert.Equal(t, "/magnet/status", reqs[1].path)
	assert.Equal(t, "agent=Seanime", reqs[1].rawQuery)
}

func TestToDebridTorrentStatus(t *testing.T) {
	tests := []struct {
		code   int
		status string
		want   debrid.TorrentItemStatus
	}{
		{0, "", debrid.TorrentItemStatusDownloading},
		{3, "", debrid.TorrentItemStatusDownloading},
		{4, "Ready", debrid.TorrentItemStatusCompleted},
		{7, "", debrid.TorrentItemStatusError},
		{9, "Internal error", debrid.TorrentItemStatusError},
		{9, "No peer after 30 minutes", debrid.TorrentItemStatusOther},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, toDebridTorrentStatus(&Torrent{StatusCode: tt.code, Status: tt.status}), "code %d %q", tt.code, tt.status)
	}
}

func TestDeleteTorrent_SendsTheKeyInTheQuery(t *testing.T) {
	a, seen := newFake(t, func(w http.ResponseWriter, r *http.Request) { success(w, nil) })
	require.NoError(t, a.Authenticate(testKey))
	require.NoError(t, a.DeleteTorrent("55"))

	reqs := seen()
	require.Len(t, reqs, 2)
	assert.Equal(t, "GET", reqs[1].method)
	assert.Equal(t, "/magnet/delete", reqs[1].path)
	assert.Equal(t, "agent=Seanime&apikey="+testKey+"&id=55", reqs[1].rawQuery)
	assert.Empty(t, reqs[1].auth)
}
