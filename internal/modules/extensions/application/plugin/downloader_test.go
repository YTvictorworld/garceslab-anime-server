package plugin

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	"seanime/internal/util"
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
	// Read on the runtime, assert here: a failed require inside a scheduled job would stop the
	// scheduler's goroutine and hang the test (#236).
	var totalBytes, speed, reads int64
	var percentage float64
	require.NoError(t, scheduler.Schedule(func() error {
		last := vm.Get("last").ToObject(vm)
		totalBytes, percentage, speed = last.Get("totalBytes").ToInteger(), last.Get("percentage").ToFloat(), last.Get("speed").ToInteger()
		reads = vm.Get("reads").ToInteger()
		return nil
	}))
	require.EqualValues(t, chunks*len(chunk), totalBytes)
	require.InDelta(t, 100.0, percentage, 0.01)
	require.EqualValues(t, 0, speed)
	require.Greater(t, reads, int64(1))
}

// Regression test for #236: the last update a watcher sends for a finished download has the speed
// set to 0. The watcher sent it with the speed of the last moment of the download when its
// 1-second tick came before the download cancelled it (a race, more likely under load); a watch
// started after the download finished always went that way, so this test is deterministic.
func TestDownloaderWatchOfAFinishedDownloadReportsNoSpeed(t *testing.T) {
	const chunks = 30
	chunk := strings.Repeat("x", 4096)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(chunks*len(chunk)))
		flusher := w.(http.Flusher)
		for range chunks {
			_, _ = w.Write([]byte(chunk))
			flusher.Flush()
			time.Sleep(30 * time.Millisecond) // over 500 ms in total, so a speed is measured
		}
	}))
	t.Cleanup(server.Close)

	dir := t.TempDir()
	appCtx := &AppContextImpl{}
	vm := goja.New()
	vm.SetFieldNameMapper(goja.UncapFieldNameMapper())
	scheduler := gojautil.NewScheduler()
	t.Cleanup(scheduler.Stop)
	ctxObj := vm.NewObject()
	appCtx.BindDownloaderToContextObj(vm, ctxObj, util.NewLogger(), newSecureTestExt(dir), scheduler)
	require.NoError(t, vm.Set("ctx", ctxObj))
	require.NoError(t, vm.Set("url", server.URL))
	require.NoError(t, vm.Set("destination", filepath.Join(dir, "download.bin")))
	require.NoError(t, scheduler.Schedule(func() error {
		_, err := vm.RunString(`globalThis.last = null; globalThis.id = ctx.downloader.download(url, destination, {})`)
		return err
	}))

	// Wait for the end of the download; a speed was measured while it ran.
	var status string
	var speedAtTheEnd int64
	require.Eventually(t, func() bool {
		_ = scheduler.Schedule(func() error {
			v, err := vm.RunString(`ctx.downloader.getProgress(id)`)
			if err != nil {
				return err
			}
			o := v.ToObject(vm)
			status, speedAtTheEnd = o.Get("status").String(), o.Get("speed").ToInteger()
			return nil
		})
		return status == "completed"
	}, 15*time.Second, 20*time.Millisecond)
	require.NotZero(t, speedAtTheEnd, "the download measured no speed; the test needs one")

	// Watch the finished download: its only update is the final one.
	require.NoError(t, scheduler.Schedule(func() error {
		_, err := vm.RunString(`ctx.downloader.watch(id, (p) => { globalThis.last = { status: p.status, speed: p.speed } })`)
		return err
	}))
	var lastStatus string
	var lastSpeed int64
	require.Eventually(t, func() bool {
		_ = scheduler.Schedule(func() error {
			if last := vm.Get("last"); last != nil && !goja.IsNull(last) {
				o := last.ToObject(vm)
				lastStatus, lastSpeed = o.Get("status").String(), o.Get("speed").ToInteger()
			}
			return nil
		})
		return lastStatus != ""
	}, 5*time.Second, 20*time.Millisecond)
	require.Equal(t, "completed", lastStatus)
	require.EqualValues(t, 0, lastSpeed, "the final update of a finished download reports a speed")
}
