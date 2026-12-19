package handlers

// #272: a debrid provider error can carry the service's URL with the user's API token (Go's HTTP
// client quotes the whole URL in its errors). The debrid routes never answer or log it: not the
// torrent list, the local download, the delete, nor the answer of an awaited stream start. The
// fake provider here returns such an error unredacted (a provider that forgot to redact).

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/playback/application/debridstream"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const leakToken = "SECRET123"

type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedLog) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedLog) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// tokenURLError is what Go's HTTP client returns when a fake debrid service redirects to a URL
// with the token, on a closed port.
func tokenURLError(t *testing.T) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/torrents/requestdl?token="+leakToken, http.StatusFound)
	}))
	defer srv.Close()
	_, err := (&http.Client{Timeout: 5 * time.Second}).Get(srv.URL)
	require.Error(t, err)
	require.Contains(t, err.Error(), leakToken)
	return fmt.Errorf("torbox: request failed: %w", err)
}

// leakyProvider fails every call that reaches the service with err.
type leakyProvider struct {
	*fakeDirectProvider
	err error
}

func (p *leakyProvider) GetTorrents() ([]*debrid.TorrentItem, error) { return nil, p.err }
func (p *leakyProvider) DeleteTorrent(string) error                  { return p.err }
func (p *leakyProvider) GetTorrentDownloadUrl(debrid.DownloadTorrentOptions) (string, error) {
	return "", p.err
}
func (p *leakyProvider) GetTorrentStreamUrl(ctx context.Context, o debrid.StreamTorrentOptions, _ chan debrid.TorrentItem) (string, error) {
	return "", p.err
}

func TestDebridRoutesNeverShowTheProviderToken(t *testing.T) {
	env, ws, fake := newViewersEnv(t)
	env.app.DebridClientRepository.(*debridstream.Repository).SetProviderForTesting(&leakyProvider{fakeDirectProvider: fake, err: tokenURLError(t)})
	logs := &lockedLog{}
	logger := zerolog.New(logs).Level(zerolog.TraceLevel)
	env.app.Logger = &logger
	_, token := env.session("Ana", "tv-ana")

	calls := []struct {
		name, method, path string
		body               any
	}{
		{"torrent list", http.MethodGet, "/api/v1/debrid/torrents", nil},
		{"delete", http.MethodDelete, "/api/v1/debrid/torrent", map[string]any{"torrentItem": map[string]any{"id": "1"}, "removeTorrent": true}},
		{"local download", http.MethodPost, "/api/v1/debrid/torrents/download", map[string]any{"torrentItem": map[string]any{"id": "1", "name": "Show"}, "destination": t.TempDir()}},
		{"awaited stream start", http.MethodPost, "/api/v1/debrid/stream/start", map[string]any{
			"mediaId": 1, "episodeNumber": 1, "aniDBEpisode": "1", "fileId": "1", "playbackType": "noneAndAwait", "clientId": "tv-ana",
			"torrent": map[string]any{"name": "torrent-lk", "infoHash": "lk", "magnetLink": "magnet:?xt=urn:btih:lk"},
		}},
	}
	for _, c := range calls {
		code, body := env.rawCall(c.method, c.path, "tv-ana", token, c.body)
		assert.GreaterOrEqual(t, code, 400, "%s: the call fails (%s)", c.name, body)
		assert.NotContains(t, body, leakToken, "%s: the answer shows the token", c.name)
	}
	for _, e := range ws.events() {
		assert.NotContains(t, e.body, leakToken, "an event shows the token: %s", e.kind)
	}
	assert.NotContains(t, logs.String(), leakToken, "the log shows the token")
}
