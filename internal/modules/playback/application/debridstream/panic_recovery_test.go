package debridstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"seanime/internal/events"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/testutil/leakcheck"
	"seanime/internal/util"
	"seanime/internal/util/result"

	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// Regression test (#336): a panic while downloading a file of a debrid release to the library
// took the whole server down (the download runs in its own goroutines). The download must fail:
// its caller hears it, it is no longer counted as active (it can be started again), and its
// goroutines end.
func TestPanicDuringADownloadFailsIt(t *testing.T) {
	// The first try fails (the server answers 500); the panic comes while waiting to retry, outside
	// the file download's own recovery.
	initTestDownload(t, 2, func(int) time.Duration { panic("test: injected panic") })
	hm := initTestDownloadManager(t)

	logger := util.NewLogger()
	ws := events.NewMockWSEventManager(logger)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	baseline := leakcheck.Baseline(t)

	repo := &Repository{
		hooks: hm,
		tune:  testTune,
		provider: mo.Some[debrid.Provider](&fakeDebridProvider{getTorrentDownloadUrl: func(debrid.DownloadTorrentOptions) (string, error) {
			return server.URL + "/episode.mkv", nil
		}}),
		logger:         logger,
		wsEventManager: ws,
		ctxMap:         result.NewMap[string, context.CancelFunc](),
	}
	waitForDownloadsBeforeCleanup(t, repo)

	done := make(chan bool, 2)
	require.NoError(t, repo.downloadTorrentItemThen("torrent-1", "episode", t.TempDir(), func(ok bool) { done <- ok }))
	select {
	case ok := <-done:
		require.False(t, ok, "a download that panicked was reported as done")
	case <-time.After(5 * time.Second):
		t.Fatal("the caller never heard that the download failed")
	}
	require.Eventually(t, func() bool { return len(repo.ctxMap.Keys()) == 0 }, 5*time.Second, time.Millisecond,
		"the failed download is still counted as active")
	require.False(t, hasDebridDownloadStatus(ws, "completed"))
	require.Empty(t, done, "the caller heard about the download twice")

	server.CloseClientConnections()
	http.DefaultTransport.(*http.Transport).CloseIdleConnections()
	leakcheck.Goroutines(t, baseline)
}
