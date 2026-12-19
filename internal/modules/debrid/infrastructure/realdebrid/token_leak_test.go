package realdebrid

// #272: a failed Real-Debrid request must never put a link that holds a token in the error or in
// the log. A fake Real-Debrid that redirects to a closed port with SECRET123 in the query.

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	debrid "seanime/internal/modules/debrid/contracts"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const leakKey = "SECRET123"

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

func TestFailedRequestsNeverShowTheToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/d/file.mkv?token="+leakKey, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	logs := &syncBuffer{}
	logger := zerolog.New(logs).Level(zerolog.TraceLevel)
	p := NewRealDebridT(&logger)
	p.baseUrl = srv.URL
	p.apiKey = mo.Some(leakKey)

	errs := map[string]error{}
	_, errs["GetTorrents"] = p.GetTorrents()
	_, errs["GetTorrent"] = p.GetTorrent("1")
	_, errs["GetTorrentDownloadUrl"] = p.GetTorrentDownloadUrl(debrid.DownloadTorrentOptions{ID: "1", FileId: "1"})
	errs["DeleteTorrent"] = p.DeleteTorrent("1")
	for call, err := range errs {
		require.Error(t, err, call)
		assert.NotContains(t, err.Error(), leakKey, "%s: the error shows the token", call)
	}
	assert.NotContains(t, logs.String(), leakKey, "the log shows the token")
}

// #278: the magnet link of a release from a private tracker carries its passkey in the trackers;
// adding it never logs it.
func TestAddTorrentNeverLogsTheMagnetPasskey(t *testing.T) {
	const passkey = "FAKEPASSKEY278"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	logs := &syncBuffer{}
	logger := zerolog.New(logs).Level(zerolog.TraceLevel)
	p := NewRealDebridT(&logger)
	p.baseUrl = srv.URL
	p.apiKey = mo.Some(leakKey)

	_, err := p.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc&tr=https%3A%2F%2Ftracker.example%2F" + passkey + "%2Fannounce"})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), passkey, "the error shows the passkey")
	assert.Contains(t, logs.String(), "Adding torrent", "the step is still logged")
	assert.NotContains(t, logs.String(), passkey, "the log shows the passkey")
}
