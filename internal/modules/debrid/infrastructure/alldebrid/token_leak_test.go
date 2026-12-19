package alldebrid

// #272: a failed AllDebrid request must never put the API key (or a link that holds a token) in
// the error or in the log. A fake AllDebrid; SECRET123 stands for the user's key.

import (
	"bytes"
	"net/http"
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

func TestFailedRequestsNeverShowTheKey(t *testing.T) {
	handlers := map[string]func(w http.ResponseWriter, r *http.Request){
		// The connection drops: Go's error quotes the request URL (DeleteTorrent sends apikey=…).
		"the connection drops": func(w http.ResponseWriter, _ *http.Request) {
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				_ = conn.Close()
			}
		},
		// A redirect to a closed port, with a token in the query.
		"a redirect fails": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://127.0.0.1:1/dl?token="+leakKey, http.StatusFound)
		},
	}
	for name, handle := range handlers {
		t.Run(name, func(t *testing.T) {
			a, _ := newFake(t, handle)
			logs := &syncBuffer{}
			logger := zerolog.New(logs).Level(zerolog.TraceLevel)
			a.logger = &logger
			a.apiKey = mo.Some(leakKey)

			errs := map[string]error{}
			_, errs["GetTorrents"] = a.GetTorrents()
			_, errs["AddTorrent"] = a.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc"})
			_, errs["GetTorrentDownloadUrl"] = a.GetTorrentDownloadUrl(debrid.DownloadTorrentOptions{ID: "1", FileId: "0"})
			errs["DeleteTorrent"] = a.DeleteTorrent("1")
			for call, err := range errs {
				require.Error(t, err, call)
				assert.NotContains(t, err.Error(), leakKey, "%s: the error shows the key", call)
			}
			assert.NotContains(t, logs.String(), leakKey, "the log shows the key")
		})
	}
}

// #278: the magnet link of a release from a private tracker carries its passkey in the trackers;
// adding it never logs it.
func TestAddTorrentNeverLogsTheMagnetPasskey(t *testing.T) {
	const passkey = "FAKEPASSKEY278"
	a, _ := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	})
	logs := &syncBuffer{}
	logger := zerolog.New(logs).Level(zerolog.TraceLevel)
	a.logger = &logger
	a.apiKey = mo.Some(leakKey)

	_, err := a.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc&tr=https%3A%2F%2Ftracker.example%2F" + passkey + "%2Fannounce"})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), passkey, "the error shows the passkey")
	assert.Contains(t, logs.String(), "AddTorrent called", "the step is still logged")
	assert.NotContains(t, logs.String(), passkey, "the log shows the passkey")
}
