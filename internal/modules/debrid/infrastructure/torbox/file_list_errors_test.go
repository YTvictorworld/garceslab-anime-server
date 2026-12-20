package torbox

// #151 review: only a release whose file list TorBox couldn't read in time is "not available
// yet" (debrid.ErrFileListUnavailable, which the file chooser shows as FILE_LIST_PENDING and the
// stream start answers by adding the release first). An outage, an invalid key or a refused
// connection is a failure of the service: it used to be marked "not available yet" too, so the TV
// said "not cached yet, use auto-select" while TorBox was down. Through the real adapter, against
// the recording fake TorBox.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	debrid "seanime/internal/modules/debrid/contracts"
	"testing"
	"time"

	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// uncachedTorBox is a fake TorBox with no cache for any hash whose torrentinfo answers with
// swarm.
func uncachedTorBox(t *testing.T, swarm func(w http.ResponseWriter, r *http.Request, call int)) *TorBox {
	t.Helper()
	f, tb := newRecordingTorBox(t)
	tb.apiKey = mo.Some(testKey)
	f.on("/torrents/checkcached", func(w http.ResponseWriter, _ *http.Request, _ int) {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": nil})
	})
	f.on("/torrents/torrentinfo", swarm)
	return tb
}

func statusAnswer(code int, body string) func(http.ResponseWriter, *http.Request, int) {
	return func(w http.ResponseWriter, _ *http.Request, _ int) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}
}

func TestGetTorrentInfo_ServiceDownIsNotFileListUnavailable(t *testing.T) {
	for _, code := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable} {
		tb := uncachedTorBox(t, statusAnswer(code, `{"success":false,"error":"DOWN"}`))
		_, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "down"})
		require.Error(t, err, "code %d", code)
		assert.NotErrorIs(t, err, debrid.ErrFileListUnavailable, "code %d is an outage, not a release that isn't ready", code)
		assert.NotErrorIs(t, err, debrid.ErrNotAuthenticated, "code %d", code)
	}
}

func TestGetTorrentInfo_InvalidKeyIsNotAuthenticated(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		f, tb := newRecordingTorBox(t)
		tb.apiKey = mo.Some(testKey)
		f.on("/torrents/checkcached", statusAnswer(code, `{"success":false,"error":"BAD_TOKEN"}`))
		// The swarm would answer: it must not be asked, a refused key isn't a release that
		// isn't ready.
		f.on("/torrents/torrentinfo", func(w http.ResponseWriter, _ *http.Request, _ int) {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{
				"name": "Show", "hash": "badkey", "files": []map[string]any{{"name": "Show/Show - 01.mkv", "size": 1}}}})
		})
		_, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "badkey"})
		require.Error(t, err, "code %d", code)
		assert.NotErrorIs(t, err, debrid.ErrFileListUnavailable, "code %d", code)
		assert.ErrorIs(t, err, debrid.ErrNotAuthenticated, "code %d", code)
		assert.Contains(t, f.paths(), "GET /torrents/checkcached", "code %d", code)
		assert.NotContains(t, f.paths(), "GET /torrents/torrentinfo", "code %d: the swarm lookup was asked", code)
	}
}

func TestGetTorrentInfo_ConnectionRefusedIsNotFileListUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens there any more: connection refused
	_, tb := newRecordingTorBox(t)
	tb.apiKey = mo.Some(testKey)
	tb.baseUrl = url
	_, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "refused"})
	require.Error(t, err)
	assert.NotErrorIs(t, err, debrid.ErrFileListUnavailable)
	assert.NotContains(t, err.Error(), testKey)
}

// TorBox's own answer that it couldn't read the metadata from the swarm in time.
func TestGetTorrentInfo_NoMetadataYetIsFileListUnavailable(t *testing.T) {
	tb := uncachedTorBox(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false,
			"detail": "Could not download full metadata for the torrent within the alloted timeout."})
	})
	_, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "nometa"})
	require.Error(t, err)
	assert.ErrorIs(t, err, debrid.ErrFileListUnavailable)
	assert.Contains(t, err.Error(), "full metadata", "TorBox's reason is kept")
}

// The swarm lookup took too long (here the HTTP client's limit, shortened for the test).
func TestGetTorrentInfo_SwarmTimeoutIsFileListUnavailable(t *testing.T) {
	tb := uncachedTorBox(t, func(w http.ResponseWriter, r *http.Request, call int) {
		select {
		case <-time.After(5 * time.Second):
		case <-r.Context().Done():
		}
	})
	tb.client.Timeout = 300 * time.Millisecond
	_, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "slow"})
	require.Error(t, err)
	assert.ErrorIs(t, err, debrid.ErrFileListUnavailable)
}
