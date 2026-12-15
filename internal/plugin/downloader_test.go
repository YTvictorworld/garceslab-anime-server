package plugin

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"seanime/internal/util"
	gojautil "seanime/internal/util/goja"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// A plugin reads the download progress (watch callbacks and getProgress) on its runtime while
// the download goroutine updates it. Before the fix both touched the same struct without a
// lock: `go test -race` reported a data race here every run.
func TestDownloaderProgressReadsDontRaceWithTheDownload(t *testing.T) {
	const chunks = 40
	chunk := strings.Repeat("x", 4096)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(chunks*len(chunk)))
		flusher := w.(http.Flusher)
		for range chunks {
			_, _ = w.Write([]byte(chunk))
			flusher.Flush()
			time.Sleep(25 * time.Millisecond)
		}
	}))
	t.Cleanup(server.Close)

	dir := t.TempDir()
	destination := filepath.Join(dir, "download.bin")
	appCtx := &AppContextImpl{}

	vm := goja.New()
	vm.SetFieldNameMapper(goja.UncapFieldNameMapper()) // plugins see lower-case field names
	scheduler := gojautil.NewScheduler()
	t.Cleanup(scheduler.Stop)
	ctxObj := vm.NewObject()
	appCtx.BindDownloaderToContextObj(vm, ctxObj, util.NewLogger(), newSecureTestExt(dir), scheduler)
	require.NoError(t, vm.Set("ctx", ctxObj))
	require.NoError(t, vm.Set("url", server.URL))
	require.NoError(t, vm.Set("destination", destination))

	// Start the download and watch it, on the runtime's scheduler like a plugin.
	require.NoError(t, scheduler.Schedule(func() error {
		_, err := vm.RunString(`
			globalThis.reads = 0
			globalThis.last = null
			globalThis.id = ctx.downloader.download(url, destination, {})
			ctx.downloader.watch(id, (p) => {
				globalThis.reads += p.totalBytes >= 0 ? 1 : 0
				globalThis.last = { status: p.status, totalBytes: p.totalBytes, percentage: p.percentage, speed: p.speed }
			})
		`)
		return err
	}))

	// Keep reading getProgress while the download runs.
	deadline := time.Now().Add(15 * time.Second)
	for {
		var status string
		require.NoError(t, scheduler.Schedule(func() error {
			v, err := vm.RunString(`(() => { const p = ctx.downloader.getProgress(id); reads += p.totalBytes >= 0 ? 1 : 0; return p.status })()`)
			if err == nil {
				status = v.String()
			}
			return err
		}))
		if status == "completed" {
			break
		}
		require.True(t, time.Now().Before(deadline), "the download did not finish: %s", status)
		time.Sleep(5 * time.Millisecond)
	}

	data, err := os.ReadFile(destination)
	require.NoError(t, err)
	require.Len(t, data, chunks*len(chunk))

	// The watcher gets the final state, with the speed set to 0.
	require.Eventually(t, func() bool {
		var done bool
		_ = scheduler.Schedule(func() error {
			done = vm.Get("last").ToObject(vm).Get("status").String() == "completed"
			return nil
		})
		return done
	}, 5*time.Second, 20*time.Millisecond)
	require.NoError(t, scheduler.Schedule(func() error {
		last := vm.Get("last").ToObject(vm)
		require.EqualValues(t, chunks*len(chunk), last.Get("totalBytes").ToInteger())
		require.InDelta(t, 100.0, last.Get("percentage").ToFloat(), 0.01)
		require.EqualValues(t, 0, last.Get("speed").ToInteger())
		require.Greater(t, vm.Get("reads").ToInteger(), int64(1))
		return nil
	}))
}
