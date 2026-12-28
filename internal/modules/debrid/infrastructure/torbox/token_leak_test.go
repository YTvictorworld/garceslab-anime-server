package torbox

// #272: a failed TorBox request must never put the API token (or the download link that holds
// it) in the error or in the log. Everything runs against a fake TorBox; SECRET123 stands for
// the user's key.

import (
	"bytes"
	"context"
	"net/http"
	debrid "seanime/internal/modules/debrid/contracts"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const leakKey = "SECRET123"

// syncBuffer is a log sink the provider's goroutines can write to while the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// hangUp closes the connection without an answer: Go's client then fails with an error that
// quotes the whole request URL (requestdl?token=…).
func hangUp(w http.ResponseWriter, _ *http.Request, _ int) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		_ = conn.Close()
	}
}

// redirectToToken redirects to a closed port with the token in the query.
func redirectToToken(w http.ResponseWriter, r *http.Request, _ int) {
	http.Redirect(w, r, "http://127.0.0.1:1/dl?token="+leakKey, http.StatusFound)
}

func newLeakTorBox(t *testing.T) (*recordingTorBox, *TorBox, *syncBuffer) {
	t.Helper()
	f, tb := newRecordingTorBox(t)
	logs := &syncBuffer{}
	logger := zerolog.New(logs).Level(zerolog.TraceLevel)
	tb.logger = &logger
	require.NoError(t, tb.Authenticate(leakKey))
	return f, tb, logs
}

func TestFailedDownloadLinkNeverShowsTheToken(t *testing.T) {
	cases := map[string]func(http.ResponseWriter, *http.Request, int){
		"the connection drops": hangUp,
		"a redirect fails":     redirectToToken,
		"the link isn't a URL": answer("https://store example/dl/ep01.mkv?token=" + leakKey + "&filename=ep01.mkv"),
		"the answer isn't JSON": func(w http.ResponseWriter, _ *http.Request, _ int) {
			_, _ = w.Write([]byte(`{"data":"https://cdn.example/dl?token=` + leakKey + `"`))
		},
		"TorBox echoes the request": func(w http.ResponseWriter, r *http.Request, _ int) { http.Error(w, "bad request "+r.URL.String(), 400) },
	}
	for name, route := range cases {
		t.Run(name, func(t *testing.T) {
			f, tb, logs := newLeakTorBox(t)
			f.on("/torrents/requestdl", route)

			_, err := tb.GetTorrentDownloadUrl(debrid.DownloadTorrentOptions{ID: "42"})
			require.Error(t, err)
			assert.NotContains(t, err.Error(), leakKey, "the error shows the token")
			assert.True(t, strings.HasPrefix(err.Error(), "debrid: Failed to get download URL"), err.Error())
			assert.NotContains(t, logs.String(), leakKey, "the log shows the token")
		})
	}
}

// The stream link step retries a failed download link and logs each failure: the log line must
// not hold the token either.
func TestStreamLinkRetriesNeverLogTheToken(t *testing.T) {
	f, tb, logs := newLeakTorBox(t)
	f.on("/torrents/mylist", answer(map[string]any{
		"id": 42, "download_present": true, "download_finished": true, "download_state": "completed",
		"files": []map[string]any{{"id": 3, "name": "Show/ep01.mkv", "short_name": "ep01.mkv"}},
	}))
	f.on("/torrents/requestdl", hangUp)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := tb.GetTorrentStreamUrl(ctx, debrid.StreamTorrentOptions{ID: "42", FileId: "Show/ep01.mkv"}, make(chan debrid.TorrentItem, 8))
	require.Error(t, err)
	assert.NotContains(t, err.Error(), leakKey)
	assert.Contains(t, logs.String(), "Failed to get download URL", "the retry was logged")
	assert.NotContains(t, logs.String(), leakKey, "the log shows the token")
}

// The auto-select's direct link to a cached file (cached_link.go) goes through the same requests.
func TestCachedFileLinkNeverShowsTheToken(t *testing.T) {
	f, tb, logs := newLeakTorBox(t)
	torrent := map[string]any{
		"id": 42, "hash": "abc", "download_present": true, "download_finished": true, "download_state": "completed",
		"files": []map[string]any{{"id": 3, "name": "Show/ep01.mkv", "short_name": "ep01.mkv"}},
	}
	f.on("/torrents/mylist", func(w http.ResponseWriter, r *http.Request, call int) {
		if r.URL.Query().Get("id") != "" {
			answer(torrent)(w, r, call)
			return
		}
		answer([]map[string]any{torrent})(w, r, call)
	})
	f.on("/torrents/requestdl", answer("https://store example/dl?token="+leakKey))

	_, err := tb.CachedFileLink(context.Background(), debrid.CachedFileLinkOptions{InfoHash: "abc", FileId: "Show/ep01.mkv"})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), leakKey)
	assert.NotContains(t, logs.String(), leakKey)
}

// #278: the magnet link of a release from a private tracker carries its passkey in the trackers;
// adding it never logs it.
func TestAddTorrentNeverLogsTheMagnetPasskey(t *testing.T) {
	const passkey = "FAKEPASSKEY278"
	f, tb, logs := newLeakTorBox(t)
	f.on("/torrents/createtorrent", hangUp)
	_, err := tb.AddTorrent(debrid.AddTorrentOptions{
		MagnetLink: "magnet:?xt=urn:btih:abc&tr=https%3A%2F%2Ftracker.example%2F" + passkey + "%2Fannounce",
		InfoHash:   "abc",
	})
	if err != nil {
		assert.NotContains(t, err.Error(), passkey, "the error shows the passkey")
	}
	assert.Contains(t, logs.String(), "Adding torrent", "the step is still logged")
	assert.NotContains(t, logs.String(), passkey, "the log shows the passkey")
}

// #100 test-server run: the server's log never names the debrid service (the PR checklist greps
// `docker compose logs` for it). A download link retrieved, its failures and retries, and adding
// a torrent log "debrid: …".
func TestLogNeverNamesTheService(t *testing.T) {
	f, tb, logs := newLeakTorBox(t)
	f.on("/torrents/requestdl", answer("https://cdn.example/dl/ep01.mkv?token="+leakKey))
	_, err := tb.GetTorrentDownloadUrl(debrid.DownloadTorrentOptions{ID: "42"})
	require.NoError(t, err)
	require.Contains(t, logs.String(), "debrid: Download link retrieved")

	f.on("/torrents/mylist", answer(map[string]any{
		"id": 42, "download_present": true, "download_finished": true, "download_state": "completed",
		"files": []map[string]any{{"id": 3, "name": "Show/ep01.mkv", "short_name": "ep01.mkv"}},
	}))
	f.on("/torrents/requestdl", hangUp)
	f.on("/torrents/createtorrent", hangUp)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = tb.GetTorrentStreamUrl(ctx, debrid.StreamTorrentOptions{ID: "42", FileId: "Show/ep01.mkv"}, make(chan debrid.TorrentItem, 8))
	require.Error(t, err)
	_, err = tb.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc", InfoHash: "abc"})
	require.Error(t, err)
	assert.NotContains(t, strings.ToLower(err.Error()), "torbox")
	assert.NotContains(t, strings.ToLower(logs.String()), "torbox", "the log names the service")
}
