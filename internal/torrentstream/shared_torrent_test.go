package torrentstream

// #151 review: the torrent client returns the same torrent when a magnet's hash is already
// added. The file chooser (30 s wait) and a stream start (1 min wait) on the same release share
// it, so the one that gives up must not drop it while the other still waits for its metadata.
// An offline client (no DHT, no trackers, no peers): the metadata never comes.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"seanime/internal/util"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sharedHashHex = "0123456789abcdef0123456789abcdef01234567"

func offlineClient(t *testing.T) (*Client, *torrent.Client) {
	t.Helper()
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = t.TempDir()
	cfg.ListenPort = 0
	cfg.NoDHT = true
	cfg.DisableTrackers = true
	cfg.NoDefaultPortForwarding = true
	cfg.DisableIPv6 = true
	cfg.Seed = false
	tc, err := torrent.NewClient(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { tc.Close() })
	c := &Client{repository: &Repository{logger: util.NewLogger()}, torrentClient: mo.Some(tc)}
	return c, tc
}

type addResult struct {
	t   *torrent.Torrent
	err error
}

// waitAdded waits until the client holds the shared hash (the first caller has added it).
func waitAdded(t *testing.T, tc *torrent.Client) *torrent.Torrent {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if tr, ok := tc.Torrent(metainfo.NewHashFromHex(sharedHashHex)); ok {
			return tr
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the torrent was never added")
	return nil
}

func assertOpen(t *testing.T, tr *torrent.Torrent, what string) {
	t.Helper()
	select {
	case <-tr.Closed():
		t.Fatalf("%s: the shared torrent was dropped", what)
	default:
	}
}

// The file chooser gives up (its context ends) while a stream start on the same release still
// waits: the start keeps waiting on an open torrent.
func TestSharedTorrent_PreviewTimeoutKeepsTheStartWaiting(t *testing.T) {
	c, tc := offlineClient(t)
	magnet := "magnet:?xt=urn:btih:" + sharedHashHex

	startCtx, cancelStart := context.WithCancel(context.Background())
	defer cancelStart()
	startDone := make(chan addResult, 1)
	go func() {
		tr, err := c.AddTorrent(startCtx, magnet)
		startDone <- addResult{tr, err}
	}()
	tr := waitAdded(t, tc)

	previewCtx, cancelPreview := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancelPreview()
	_, err := c.AddTorrent(previewCtx, magnet)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	assertOpen(t, tr, "after the preview's timeout")
	select {
	case res := <-startDone:
		t.Fatalf("the start stopped waiting when the preview gave up: %v", res.err)
	case <-time.After(100 * time.Millisecond):
	}

	// The start gives up too: now nobody waits, the torrent is dropped.
	cancelStart()
	res := <-startDone
	assert.ErrorIs(t, res.err, context.Canceled, "the start ended by its own context, not \"torrent closed\"")
	select {
	case <-tr.Closed():
	case <-time.After(5 * time.Second):
		t.Fatal("the last waiter giving up should drop the torrent")
	}
}

// The opposite: a stream start gives up (cancelled) while the file chooser on the same release
// still waits.
func TestSharedTorrent_StartCancelKeepsThePreviewWaiting(t *testing.T) {
	c, tc := offlineClient(t)
	magnet := "magnet:?xt=urn:btih:" + sharedHashHex

	previewCtx, cancelPreview := context.WithCancel(context.Background())
	defer cancelPreview()
	previewDone := make(chan addResult, 1)
	go func() {
		tr, err := c.AddTorrent(previewCtx, magnet)
		previewDone <- addResult{tr, err}
	}()
	tr := waitAdded(t, tc)

	startCtx, cancelStart := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancelStart()
	_, err := c.AddTorrent(startCtx, magnet)
	require.True(t, errors.Is(err, context.DeadlineExceeded), "start: %v", err)

	assertOpen(t, tr, "after the start gave up")
	select {
	case res := <-previewDone:
		t.Fatalf("the preview stopped waiting when the start gave up: %v", res.err)
	case <-time.After(100 * time.Millisecond):
	}

	cancelPreview()
	res := <-previewDone
	assert.ErrorIs(t, res.err, context.Canceled)
}

// torrentFile writes a .torrent for a small file, so adding it has its metadata at once (an
// offline client can load it without peers).
func torrentFile(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	content := filepath.Join(dir, name+".mkv")
	require.NoError(t, os.WriteFile(content, []byte("not really a video, "+name), 0o600))
	info := metainfo.Info{PieceLength: 16 * 1024}
	require.NoError(t, info.BuildFromFilePath(content))
	b, err := bencode.Marshal(info)
	require.NoError(t, err)
	mi := metainfo.MetaInfo{InfoBytes: b}
	path := filepath.Join(dir, name+".torrent")
	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, mi.Write(f))
	require.NoError(t, f.Close())
	return path
}

// A stream start of release X waits for its metadata; the file chooser of ANOTHER release Y
// loads Y's list. Adding Y drops the excess torrents, and it must spare X, which someone still
// waits for (before: X failed with "torrent closed" the moment Y was loaded).
func TestSharedTorrent_OtherReleaseLoadedKeepsTheWaitingStart(t *testing.T) {
	c, tc := offlineClient(t)
	magnetX := "magnet:?xt=urn:btih:" + sharedHashHex

	startCtx, cancelStart := context.WithCancel(context.Background())
	defer cancelStart()
	startDone := make(chan addResult, 1)
	go func() {
		tr, err := c.AddTorrent(startCtx, magnetX)
		startDone <- addResult{tr, err}
	}()
	x := waitAdded(t, tc)

	y, err := c.AddTorrent(context.Background(), torrentFile(t, "other-release"))
	require.NoError(t, err)
	require.NotEqual(t, x.InfoHash(), y.InfoHash())

	assertOpen(t, x, "after another release was loaded")
	select {
	case res := <-startDone:
		t.Fatalf("the start stopped waiting when another release was loaded: %v", res.err)
	case <-time.After(100 * time.Millisecond):
	}

	cancelStart()
	assert.ErrorIs(t, (<-startDone).err, context.Canceled)
}

// fakeTimers replaces time.AfterFunc: fire runs the scheduled functions.
type fakeTimers struct {
	mu    sync.Mutex
	funcs []func()
	delay []time.Duration
}

func (f *fakeTimers) afterFunc(d time.Duration, fn func()) func() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := len(f.funcs)
	f.funcs = append(f.funcs, fn)
	f.delay = append(f.delay, d)
	return func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		stopped := f.funcs[i] != nil
		f.funcs[i] = nil
		return stopped
	}
}

func (f *fakeTimers) fire() {
	f.mu.Lock()
	funcs := f.funcs
	f.funcs = make([]func(), len(funcs))
	f.mu.Unlock()
	for _, fn := range funcs {
		if fn != nil {
			fn()
		}
	}
}

func isClosed(tr *torrent.Torrent) bool {
	select {
	case <-tr.Closed():
		return true
	default:
		return false
	}
}

// A torrent only the file chooser loaded is dropped after a few minutes without use: it would
// otherwise announce itself and keep peer connections until the next torrent is added.
func TestIdleDrop_PreviewOnlyTorrentIsDropped(t *testing.T) {
	c, _ := offlineClient(t)
	timers := &fakeTimers{}
	c.afterFunc = timers.afterFunc

	tr, err := c.AddTorrentForPreview(context.Background(), torrentFile(t, "preview-only"))
	require.NoError(t, err)
	require.Len(t, timers.delay, 1)
	assert.Equal(t, previewIdleDrop, timers.delay[0])
	assert.False(t, isClosed(tr), "not before the delay")

	timers.fire()
	assert.True(t, isClosed(tr), "dropped once idle")
}

// A stream start that took the file chooser's torrent keeps it: the idle cleanup leaves it.
func TestIdleDrop_ClaimedByAStartIsKept(t *testing.T) {
	c, _ := offlineClient(t)
	timers := &fakeTimers{}
	c.afterFunc = timers.afterFunc
	file := torrentFile(t, "then-played")

	tr, err := c.AddTorrentForPreview(context.Background(), file)
	require.NoError(t, err)
	started, err := c.AddTorrent(context.Background(), file)
	require.NoError(t, err)
	require.Equal(t, tr, started, "the same torrent")

	timers.fire()
	assert.False(t, isClosed(tr), "a start uses it")
}

// Someone waiting for the torrent's metadata when the delay ends keeps it too.
func TestIdleDrop_WaitedForIsKept(t *testing.T) {
	c, tc := offlineClient(t)
	timers := &fakeTimers{}
	c.afterFunc = timers.afterFunc
	file := torrentFile(t, "waited")

	tr, err := c.AddTorrentForPreview(context.Background(), file)
	require.NoError(t, err)
	// another file chooser on the same release, still registered as waiting
	c.waitersMu.Lock()
	c.waiters[tr.InfoHash()]++
	c.waitersMu.Unlock()

	timers.fire()
	assert.False(t, isClosed(tr))
	_, ok := tc.Torrent(tr.InfoHash())
	assert.True(t, ok)
}

// A release played (claimed by its stream start) and stopped (its torrent dropped by the stop,
// not by this file) is later opened in the file chooser: the idle cleanup must apply to the new
// torrent (before: the old claim stayed and nothing was scheduled).
func TestIdleDrop_PlayedThenStoppedThenPreviewedIsDropped(t *testing.T) {
	c, _ := offlineClient(t)
	timers := &fakeTimers{}
	c.afterFunc = timers.afterFunc
	file := torrentFile(t, "played-before")

	played, err := c.AddTorrent(context.Background(), file)
	require.NoError(t, err)
	played.Drop() // the playback stops and drops its torrent (stream.go)
	<-played.Closed()

	tr, err := c.AddTorrentForPreview(context.Background(), file)
	require.NoError(t, err)
	require.Len(t, timers.delay, 1, "an idle cleanup is scheduled for the new torrent")
	timers.fire()
	assert.True(t, isClosed(tr), "dropped once idle")
}

// What is remembered per hash stays bounded by the torrents the client holds, whatever path
// dropped them (before: one claim per release ever played).
func TestIdleDrop_StateStaysBounded(t *testing.T) {
	c, tc := offlineClient(t)
	c.afterFunc = (&fakeTimers{}).afterFunc
	for i := range 20 {
		tr, err := c.AddTorrent(context.Background(), torrentFile(t, "release-"+strconv.Itoa(i)))
		require.NoError(t, err)
		tr.Drop() // dropped by the playback stop, not by this file
		<-tr.Closed()
		pv, err := c.AddTorrentForPreview(context.Background(), torrentFile(t, "preview-"+strconv.Itoa(i)))
		require.NoError(t, err)
		pv.Drop()
		<-pv.Closed()
	}
	c.waitersMu.Lock()
	claimed, timersLeft := len(c.claimed), len(c.idleTimers)
	c.waitersMu.Unlock()
	held := len(tc.Torrents()) + 1 // the last add's own entry
	assert.LessOrEqual(t, claimed, held, "claims")
	assert.LessOrEqual(t, timersLeft, held, "idle timers")
}

// Shutting the client down stops every idle cleanup and forgets them: none fires later on the
// next client.
func TestIdleDrop_ShutdownStopsTheTimers(t *testing.T) {
	c, _ := offlineClient(t)
	timers := &fakeTimers{}
	c.afterFunc = timers.afterFunc
	claimedFile := torrentFile(t, "claimed-before-shutdown")
	_, err := c.AddTorrent(context.Background(), claimedFile)
	require.NoError(t, err)
	_, err = c.AddTorrentForPreview(context.Background(), torrentFile(t, "before-shutdown"))
	require.NoError(t, err)
	// the claimed torrent stays (re-added after the preview's add dropped it)
	c.waitersMu.Lock()
	c.claimed[metainfo.HashBytes([]byte("stale claim"))] = true
	c.waitersMu.Unlock()

	c.Shutdown()

	timers.mu.Lock()
	for i, fn := range timers.funcs {
		assert.Nil(t, fn, "idle cleanup %d still scheduled after shutdown", i)
	}
	timers.mu.Unlock()
	c.waitersMu.Lock()
	assert.Empty(t, c.idleTimers)
	assert.Empty(t, c.claimed)
	c.waitersMu.Unlock()
}
