package debridstream

// #272: a provider error can carry the provider's URL with the user's API token (Go's HTTP client
// quotes the whole URL in its errors). The providers redact their errors now; the stream start
// redacts again before anything reaches the client (the "Failed to …" status, an awaited start's
// answer, a plugin's promise) or the log. Here the provider returns such an error unredacted.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"seanime/internal/events"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const leakToken = "SECRET123"

// tokenURLError is the error Go's HTTP client returns when a fake debrid service redirects to a
// download URL with the token, on a closed port: `Get "http://127.0.0.1:1/requestdl?token=…": …`.
func tokenURLError(t *testing.T) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/torrents/requestdl?token="+leakToken+"&torrent_id=1", http.StatusFound)
	}))
	defer srv.Close()
	_, err := (&http.Client{Timeout: 5 * time.Second}).Get(srv.URL)
	require.Error(t, err)
	require.Contains(t, err.Error(), leakToken, "the setup makes an error with the token")
	return fmt.Errorf("torbox: Failed to get download URL: %w", err)
}

// eventsText is every event the clients got, as text.
func eventsText(ws *recordingWS) string {
	var b strings.Builder
	for _, e := range ws.all() {
		fmt.Fprintf(&b, "%s %s %+v\n", e.client, e.kind, e.payload)
	}
	return b.String()
}

func TestFailedLinkNeverShowsTheProviderToken(t *testing.T) {
	leak := tokenURLError(t)
	var logs *syncBuffer
	a := startAwaited(t, "link fails with the token", "sess-leak", directOpts("lk1"), func(p *flowProvider) {
		p.fail["item-lk1"] = leak
	}, func(s *flowScenario) { logs = captureLogs(s.repo) })
	close(a.s.provider.gate("item-lk1"))

	err := a.answer(t) // what the HTTP answer of an awaited start and a plugin's promise show
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Failed to get download URL", "the plain reason stays")
	assert.NotContains(t, err.Error(), leakToken, "the answer shows the token")
	a.s.waitMessage("Failed to get stream URL")
	assert.NotContains(t, eventsText(a.s.ws), leakToken, "an event shows the token")
	for _, st := range a.rec.last().steps() {
		assert.NotContains(t, st.Reason, leakToken, "a step's reason shows the token")
	}
	waitFor(t, "the failure in the log", func() bool { return strings.Contains(logs.String(), "Failed to get stream URL") })
	assert.NotContains(t, logs.String(), leakToken, "the log shows the token")
	assert.Equal(t, domain.StartFailed, a.rec.last().state())
}

func TestFailedAddNeverShowsTheProviderToken(t *testing.T) {
	var out strings.Builder
	s := newFlowScenario(t, &out, "add fails with the token", func(p *flowProvider) { p.addErr = tokenURLError(t) })
	logs := captureLogs(s.repo)

	err := s.repo.StartStream(context.Background(), directOpts("lk2"))
	require.Error(t, err) // what the HTTP answer shows
	assert.Contains(t, err.Error(), "Failed to add torrent")
	assert.NotContains(t, err.Error(), leakToken, "the answer shows the token")
	assert.NotContains(t, eventsText(s.ws), leakToken, "an event shows the token")
	assert.NotContains(t, logs.String(), leakToken, "the log shows the token")
}

// The local download of a debrid file (download.go) logs its link and toasts its failures: the
// link's token stays out of both, and out of the downloaded file's name.
func TestLocalDownloadNeverShowsTheToken(t *testing.T) {
	initTestDownload(t, 1, func(int) time.Duration { return 0 })
	var hangUp atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hangUp.Load() && r.Method == http.MethodGet {
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				_ = conn.Close()
			}
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("data"))
	}))
	t.Cleanup(srv.Close)
	link := srv.URL + "/dl/ep01.mkv?token=" + leakToken

	for _, failing := range []bool{true, false} {
		hangUp.Store(failing)
		ws := &recordingWS{MockWSEventManager: events.NewMockWSEventManager(util.NewLogger())}
		repo := &Repository{wsEventManager: ws, tune: testTune}
		logs := captureLogs(repo)
		destination := t.TempDir()

		ok := repo.downloadFileR(context.Background(), "torrent-1", link, destination, result.NewMap[string, downloadStatus]())
		require.Equal(t, !failing, ok)
		assert.NotContains(t, eventsText(ws), leakToken, "a toast shows the token")
		assert.NotContains(t, logs.String(), leakToken, "the log shows the token")
		if !failing {
			_, err := os.Stat(filepath.Join(destination, "ep01.mkv"))
			assert.NoError(t, err, "the file is named after the link's path, without its query")
		}
	}
}
