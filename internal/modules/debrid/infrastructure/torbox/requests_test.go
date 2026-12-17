package torbox

// Characterization tests (refactor step S-13): they lock how the TorBox adapter builds its
// requests and maps TorBox's answers today, so moving it into the debrid module can be checked
// against them. Everything runs against a fake TorBox API on httptest; no real TorBox, no real key.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"seanime/internal/constants"
	debrid "seanime/internal/modules/debrid/contracts"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testKey = "test-key"

// seenRequest is one request the fake TorBox received.
type seenRequest struct {
	Method      string
	Path        string
	Query       map[string]string
	Auth        string
	UserAgent   string
	ContentType string
	Body        []byte
}

// recordingTorBox answers each path with a scripted function and records every request.
type recordingTorBox struct {
	mu     sync.Mutex
	seen   []seenRequest
	routes map[string]func(w http.ResponseWriter, r *http.Request, call int)
	calls  map[string]int
}

func newRecordingTorBox(t *testing.T) (*recordingTorBox, *TorBox) {
	t.Helper()
	f := &recordingTorBox{routes: map[string]func(http.ResponseWriter, *http.Request, int){}, calls: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		q := map[string]string{}
		for k, v := range r.URL.Query() {
			q[k] = strings.Join(v, ",")
		}
		f.mu.Lock()
		f.seen = append(f.seen, seenRequest{
			Method: r.Method, Path: r.URL.Path, Query: q, Auth: r.Header.Get("Authorization"),
			UserAgent: r.Header.Get("User-Agent"), ContentType: r.Header.Get("Content-Type"), Body: body,
		})
		route := f.routes[r.URL.Path]
		call := f.calls[r.URL.Path]
		f.calls[r.URL.Path]++
		f.mu.Unlock()
		if route == nil {
			http.NotFound(w, r)
			return
		}
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		route(w, r, call)
	}))
	t.Cleanup(srv.Close)
	logger := zerolog.Nop()
	tb := NewTorBox(&logger).(*TorBox)
	tb.baseUrl = srv.URL
	return f, tb
}

func (f *recordingTorBox) on(path string, h func(w http.ResponseWriter, r *http.Request, call int)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.routes[path] = h
}

func (f *recordingTorBox) requests() []seenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seenRequest(nil), f.seen...)
}

func (f *recordingTorBox) paths() []string {
	var out []string
	for _, r := range f.requests() {
		out = append(out, r.Method+" "+r.Path)
	}
	return out
}

func answer(data any) func(http.ResponseWriter, *http.Request, int) {
	return func(w http.ResponseWriter, _ *http.Request, _ int) {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
	}
}

func TestGetSettings(t *testing.T) {
	_, tb := newRecordingTorBox(t)
	assert.Equal(t, debrid.Settings{ID: "torbox", Name: "TorBox"}, tb.GetSettings())
}

func TestAuthenticate_OnlyKeepsTheKey(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	require.NoError(t, tb.Authenticate(testKey))
	assert.Empty(t, f.requests(), "Authenticate doesn't call TorBox")
}

func TestNotAuthenticated_NoRequest(t *testing.T) {
	f, tb := newRecordingTorBox(t)

	_, err := tb.GetTorrents()
	assert.ErrorIs(t, err, debrid.ErrNotAuthenticated)
	assert.Equal(t, "torbox: Failed to get torrents: torbox: Failed to get torrents: not authenticated", err.Error())

	_, err = tb.GetTorrentDownloadUrl(debrid.DownloadTorrentOptions{ID: "1"})
	assert.ErrorIs(t, err, debrid.ErrNotAuthenticated)

	_, err = tb.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc"})
	assert.ErrorIs(t, err, debrid.ErrNotAuthenticated)

	assert.Empty(t, f.requests())
}

func TestRequestHeaders(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/mylist", answer([]any{}))
	require.NoError(t, tb.Authenticate(testKey))

	_, err := tb.GetTorrents()
	require.NoError(t, err)

	reqs := f.requests()
	require.Len(t, reqs, 1)
	assert.Equal(t, "GET", reqs[0].Method)
	assert.Equal(t, "/torrents/mylist", reqs[0].Path)
	assert.Equal(t, map[string]string{"bypass_cache": "true"}, reqs[0].Query)
	assert.Equal(t, "Bearer "+testKey, reqs[0].Auth)
	assert.Equal(t, "Seanime/"+constants.Version, reqs[0].UserAgent)
	assert.Equal(t, "application/json", reqs[0].ContentType)
}

func TestGetTorrents_MapsAndSortsNewestFirst(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/mylist", answer([]map[string]any{
		{
			"id": 11, "hash": "aaa", "name": "Older", "size": 1500000000, "progress": 0.456,
			"eta": 3725, "download_state": "downloading", "download_speed": 2500000, "seeds": 7,
			"created_at": "2026-01-02T03:04:05.123456Z", "download_present": false,
		},
		{
			"id": 12, "hash": "bbb", "name": "Newer", "size": 2048, "progress": 1,
			"download_state": "uploading", "download_present": true, "download_finished": true,
			"created_at": "2026-02-03T04:05:06Z",
		},
	}))
	require.NoError(t, tb.Authenticate(testKey))

	got, err := tb.GetTorrents()
	require.NoError(t, err)
	require.Len(t, got, 2)

	assert.Equal(t, &debrid.TorrentItem{
		ID: "12", Name: "Newer", Hash: "bbb", Size: 2048, FormattedSize: "2.0 KiB",
		CompletionPercentage: 100, ETA: "0 seconds left", Status: debrid.TorrentItemStatusSeeding,
		AddedAt: "2026-02-03T04:05:06Z", Speed: "0 KiB/s", Seeders: 0, IsReady: true,
	}, got[0])
	assert.Equal(t, &debrid.TorrentItem{
		ID: "11", Name: "Older", Hash: "aaa", Size: 1500000000, FormattedSize: "1.4 GiB",
		CompletionPercentage: 45, ETA: "1 hours left", Status: debrid.TorrentItemStatusDownloading,
		AddedAt: "2026-01-02T03:04:05Z", Speed: "2.4 MiB/s", Seeders: 7, IsReady: false,
	}, got[1])
}

func TestGetTorrents_KeepsAtMost500(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	list := make([]map[string]any, 0, 520)
	for i := 0; i < 520; i++ {
		list = append(list, map[string]any{"id": i + 1, "created_at": time.Date(2026, 1, 1, 0, 0, i, 0, time.UTC).Format(time.RFC3339)})
	}
	f.on("/torrents/mylist", answer(list))
	require.NoError(t, tb.Authenticate(testKey))

	got, err := tb.GetTorrents()
	require.NoError(t, err)
	require.Len(t, got, 500)
	// The first 500 of TorBox's list are kept, then sorted newest first.
	assert.Equal(t, "500", got[0].ID)
	assert.Equal(t, "1", got[499].ID)
}

func TestToDebridTorrentStatus(t *testing.T) {
	tests := []struct {
		state             string
		present, finished bool
		want              debrid.TorrentItemStatus
	}{
		{"uploading", true, true, debrid.TorrentItemStatusSeeding},
		{"completed", true, true, debrid.TorrentItemStatusCompleted},
		{"downloading", true, true, debrid.TorrentItemStatusCompleted},
		{"downloading", false, false, debrid.TorrentItemStatusDownloading},
		{"metaDL", false, false, debrid.TorrentItemStatusDownloading},
		{"stalled", false, false, debrid.TorrentItemStatusStalled},
		{"stalled (no seeds)", false, false, debrid.TorrentItemStatusStalled},
		{"completed", false, true, debrid.TorrentItemStatusCompleted},
		{"cached", true, false, debrid.TorrentItemStatusCompleted},
		{"paused", false, false, debrid.TorrentItemStatusPaused},
		{"uploading", false, true, debrid.TorrentItemStatusOther},
		{"error", false, false, debrid.TorrentItemStatusOther},
		{"", false, false, debrid.TorrentItemStatusOther},
	}
	for _, tt := range tests {
		got := toDebridTorrentStatus(&Torrent{DownloadState: tt.state, DownloadPresent: tt.present, DownloadFinished: tt.finished})
		assert.Equal(t, tt.want, got, "state %q present %v finished %v", tt.state, tt.present, tt.finished)
	}
}

func TestGetTorrent_AsksForOneTorrent(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/mylist", answer(map[string]any{"id": 42, "name": "Show", "hash": "abc", "download_state": "paused"}))
	require.NoError(t, tb.Authenticate(testKey))

	got, err := tb.GetTorrent("42")
	require.NoError(t, err)
	assert.Equal(t, "42", got.ID)
	assert.Equal(t, "Show", got.Name)
	assert.Equal(t, debrid.TorrentItemStatusPaused, got.Status)

	reqs := f.requests()
	require.Len(t, reqs, 1)
	assert.Equal(t, map[string]string{"bypass_cache": "true", "id": "42"}, reqs[0].Query)
}

func TestAddTorrent_ReusesTorrentAlreadyInAccount(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/mylist", answer([]map[string]any{{"id": 5, "hash": "other"}, {"id": 9, "hash": "ABCDEF"}}))
	require.NoError(t, tb.Authenticate(testKey))

	id, err := tb.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abcdef", InfoHash: "abcdef"})
	require.NoError(t, err)
	assert.Equal(t, "9", id, "matched case-insensitively")
	assert.Equal(t, []string{"GET /torrents/mylist"}, f.paths())
}

func TestAddTorrent_PostsTheMagnetAsAForm(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/mylist", answer([]map[string]any{{"id": 5, "hash": "other"}}))
	f.on("/torrents/createtorrent", answer(map[string]any{"torrent_id": 77, "name": "Show", "hash": "abcdef"}))
	require.NoError(t, tb.Authenticate(testKey))

	magnet := "magnet:?xt=urn:btih:abcdef&dn=Show%20[Group]&tr=udp%3A%2F%2Ftracker.example.org%3A1337"
	id, err := tb.AddTorrent(debrid.AddTorrentOptions{MagnetLink: magnet, InfoHash: "abcdef", SelectFileId: "ignored"})
	require.NoError(t, err)
	assert.Equal(t, "77", id)
	assert.Equal(t, []string{"GET /torrents/mylist", "POST /torrents/createtorrent"}, f.paths())

	create := f.requests()[1]
	assert.Equal(t, "Bearer "+testKey, create.Auth)
	assert.Equal(t, map[string][]string{"magnet": {magnet}}, multipartFields(t, create), "only the magnet is sent")
}

func TestAddTorrent_WithoutInfoHashDoesNotListTheAccount(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/createtorrent", answer(map[string]any{"torrent_id": 3}))
	require.NoError(t, tb.Authenticate(testKey))

	id, err := tb.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc"})
	require.NoError(t, err)
	assert.Equal(t, "3", id)
	assert.Equal(t, []string{"POST /torrents/createtorrent"}, f.paths())
}

func TestAddTorrent_Errors(t *testing.T) {
	t.Run("not successful", func(t *testing.T) {
		f, tb := newRecordingTorBox(t)
		f.on("/torrents/createtorrent", func(w http.ResponseWriter, _ *http.Request, _ int) {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "detail": "Invalid magnet"})
		})
		require.NoError(t, tb.Authenticate(testKey))
		_, err := tb.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc"})
		require.Error(t, err)
		assert.Equal(t, "torbox: Failed to add torrent: request failed: Invalid magnet", err.Error())
	})
	t.Run("rate limited", func(t *testing.T) {
		f, tb := newRecordingTorBox(t)
		f.on("/torrents/createtorrent", func(w http.ResponseWriter, _ *http.Request, _ int) {
			w.WriteHeader(http.StatusTooManyRequests)
		})
		require.NoError(t, tb.Authenticate(testKey))
		_, err := tb.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc"})
		assert.ErrorIs(t, err, debrid.ErrRateLimited)
	})
	t.Run("server error", func(t *testing.T) {
		f, tb := newRecordingTorBox(t)
		f.on("/torrents/createtorrent", func(w http.ResponseWriter, _ *http.Request, _ int) {
			http.Error(w, `{"detail":"DOWNLOAD_SERVER_ERROR"}`, http.StatusInternalServerError)
		})
		require.NoError(t, tb.Authenticate(testKey))
		_, err := tb.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc"})
		require.Error(t, err)
		assert.Equal(t, "torbox: Failed to add torrent: request failed: code 500, body: {\"detail\":\"DOWNLOAD_SERVER_ERROR\"}\n", err.Error())
	})
	t.Run("not JSON", func(t *testing.T) {
		f, tb := newRecordingTorBox(t)
		f.on("/torrents/createtorrent", func(w http.ResponseWriter, _ *http.Request, _ int) {
			_, _ = w.Write([]byte("<html>"))
		})
		require.NoError(t, tb.Authenticate(testKey))
		_, err := tb.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc"})
		require.Error(t, err)
		assert.True(t, strings.HasPrefix(err.Error(), "torbox: Failed to add torrent: "), err.Error())
	})
}

func TestGetTorrentDownloadUrl_WholeTorrentAsksForAZip(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/requestdl", answer("https://cdn.example/dl/pack.zip?token=signed&filename=Show Pack.zip"))
	require.NoError(t, tb.Authenticate(testKey))

	got, err := tb.GetTorrentDownloadUrl(debrid.DownloadTorrentOptions{ID: "42"})
	require.NoError(t, err)
	assert.Equal(t, "https://cdn.example/dl/pack.zip?token=signed&filename=Show%20Pack.zip", got)

	reqs := f.requests()
	require.Len(t, reqs, 1)
	assert.Equal(t, map[string]string{"token": testKey, "torrent_id": "42", "zip_link": "true", "append_name": "true"}, reqs[0].Query)
}

func TestGetTorrentStreamUrl_ReadyAtOnce(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/mylist", answer(map[string]any{
		"id": 42, "name": "Show", "download_present": true, "download_finished": true, "download_state": "completed",
		"files": []map[string]any{
			{"id": 3, "name": "Show/ep01.mkv", "short_name": "ep01.mkv", "size": 100},
			{"id": 4, "name": "Show/ep02.mkv", "short_name": "ep02.mkv", "size": 200},
		},
	}))
	f.on("/torrents/requestdl", answer("https://cdn.example/dl/ep02.mkv?token=signed"))
	require.NoError(t, tb.Authenticate(testKey))

	itemCh := make(chan debrid.TorrentItem, 4)
	got, err := tb.GetTorrentStreamUrl(context.Background(), debrid.StreamTorrentOptions{ID: "42", FileId: "Show/ep02.mkv"}, itemCh)
	require.NoError(t, err)
	assert.Equal(t, "https://cdn.example/dl/ep02.mkv?token=signed", got)

	// One look at the torrent: the download link reuses its file list.
	assert.Equal(t, []string{"GET /torrents/mylist", "GET /torrents/requestdl"}, f.paths())
	assert.Equal(t, map[string]string{"token": testKey, "torrent_id": "42", "file_id": "4", "append_name": "true"}, f.requests()[1].Query)

	require.Len(t, itemCh, 1)
	item := <-itemCh
	assert.Equal(t, "42", item.ID)
	assert.True(t, item.IsReady)
}

func TestGetTorrentStreamUrl_WaitsUntilReady(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/mylist", func(w http.ResponseWriter, r *http.Request, call int) {
		ready := call >= 1
		answer(map[string]any{
			"id": 42, "download_present": ready, "download_finished": ready, "download_state": "downloading", "progress": 0.5,
			"files": []map[string]any{{"id": 3, "name": "Show/ep01.mkv", "short_name": "ep01.mkv"}},
		})(w, r, call)
	})
	f.on("/torrents/requestdl", answer("https://cdn.example/dl/ep01.mkv"))
	require.NoError(t, tb.Authenticate(testKey))

	itemCh := make(chan debrid.TorrentItem, 4)
	start := time.Now()
	got, err := tb.GetTorrentStreamUrl(context.Background(), debrid.StreamTorrentOptions{ID: "42", FileId: "Show/ep01.mkv"}, itemCh)
	require.NoError(t, err)
	assert.Equal(t, "https://cdn.example/dl/ep01.mkv", got)
	assert.GreaterOrEqual(t, time.Since(start), 1400*time.Millisecond, "polls every 1.5 s")
	assert.Equal(t, []string{"GET /torrents/mylist", "GET /torrents/mylist", "GET /torrents/requestdl"}, f.paths())

	require.Len(t, itemCh, 2)
	first := <-itemCh
	assert.False(t, first.IsReady)
	assert.Equal(t, debrid.TorrentItemStatusDownloading, first.Status)
	assert.Equal(t, 50, first.CompletionPercentage)
}

func TestGetTorrentStreamUrl_StopsWhenCancelled(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/mylist", answer(map[string]any{"id": 42, "download_state": "downloading"}))
	require.NoError(t, tb.Authenticate(testKey))

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := tb.GetTorrentStreamUrl(ctx, debrid.StreamTorrentOptions{ID: "42"}, make(chan debrid.TorrentItem))
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Equal(t, []string{"GET /torrents/mylist"}, f.paths())
}

func TestGetTorrentStreamUrl_GivesUpAfterFiveFailedLooks(t *testing.T) {
	if testing.Short() {
		t.Skip("waits 6 s")
	}
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/mylist", func(w http.ResponseWriter, _ *http.Request, _ int) {
		http.Error(w, "boom", http.StatusBadGateway)
	})
	require.NoError(t, tb.Authenticate(testKey))

	_, err := tb.GetTorrentStreamUrl(context.Background(), debrid.StreamTorrentOptions{ID: "42"}, make(chan debrid.TorrentItem))
	require.Error(t, err)
	assert.Equal(t, "torbox: Failed to get torrent: torbox: Failed to get torrent: request failed: code 502, body: boom\n", err.Error())
	assert.Len(t, f.paths(), 5)
}

func TestDeleteTorrent_SendsTheControlOperation(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/controltorrent", answer(nil))
	require.NoError(t, tb.Authenticate(testKey))

	require.NoError(t, tb.DeleteTorrent("42"))
	reqs := f.requests()
	require.Len(t, reqs, 1)
	assert.Equal(t, "POST", reqs[0].Method)
	assert.Equal(t, "application/json", reqs[0].ContentType)
	assert.JSONEq(t, `{"torrent_id":42,"operation":"delete"}`, string(reqs[0].Body))
}

func TestDeleteTorrent_Error(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/controltorrent", func(w http.ResponseWriter, _ *http.Request, _ int) {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "detail": "nope"})
	})
	require.NoError(t, tb.Authenticate(testKey))
	err := tb.DeleteTorrent("42")
	require.Error(t, err)
	assert.Equal(t, "torbox: Failed to delete torrent: request failed: nope", err.Error())
}

func TestErrorsNeverCarryTheKey(t *testing.T) {
	f, tb := newRecordingTorBox(t)
	f.on("/torrents/requestdl", func(w http.ResponseWriter, _ *http.Request, _ int) {
		http.Error(w, "bad", http.StatusBadRequest)
	})
	require.NoError(t, tb.Authenticate(testKey))
	_, err := tb.GetTorrentDownloadUrl(debrid.DownloadTorrentOptions{ID: "42"})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), testKey)
	var se *statusError
	assert.True(t, errors.As(err, &se))
}

// multipartFields reads the form fields of a multipart request body.
func multipartFields(t *testing.T, r seenRequest) map[string][]string {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(r.ContentType)
	require.NoError(t, err)
	require.Equal(t, "multipart/form-data", mediaType)
	form, err := multipart.NewReader(strings.NewReader(string(r.Body)), params["boundary"]).ReadForm(1 << 20)
	require.NoError(t, err)
	return form.Value
}
