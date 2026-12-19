package premiumize

// #272: a failed Premiumize request must never put a link that holds a token in the error or in
// the log. A fake Premiumize that redirects to a closed port with SECRET123 in the query.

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

func TestFailedRequestsNeverShowTheToken(t *testing.T) {
	p, _ := newFake(t, &fakeHashStore{rows: map[string]string{}}, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/dl/file.mkv?token="+leakKey, http.StatusFound)
	})
	logs := &syncBuffer{}
	logger := zerolog.New(logs).Level(zerolog.TraceLevel)
	p.logger = &logger
	p.apiKey = mo.Some(leakKey)

	errs := map[string]error{}
	_, errs["GetTorrents"] = p.GetTorrents()
	_, errs["GetTorrent"] = p.GetTorrent("1")
	_, errs["AddTorrent"] = p.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc"})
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
	p, _ := newFake(t, &fakeHashStore{rows: map[string]string{}}, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	})
	logs := &syncBuffer{}
	logger := zerolog.New(logs).Level(zerolog.TraceLevel)
	p.logger = &logger
	p.apiKey = mo.Some(leakKey)

	_, err := p.AddTorrent(debrid.AddTorrentOptions{MagnetLink: "magnet:?xt=urn:btih:abc&tr=https%3A%2F%2Ftracker.example%2F" + passkey + "%2Fannounce"})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), passkey, "the error shows the passkey")
	assert.Contains(t, logs.String(), "AddTorrent called", "the step is still logged")
	assert.NotContains(t, logs.String(), passkey, "the log shows the passkey")
}
