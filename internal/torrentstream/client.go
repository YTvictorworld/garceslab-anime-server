package torrentstream

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"seanime/internal/util"
	"strings"
	"sync"
	"time"

	alog "github.com/anacrolix/log"
	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"github.com/samber/mo"
	"golang.org/x/time/rate"
)

type (
	Client struct {
		repository *Repository

		torrentClient        mo.Option[*torrent.Client]
		currentTorrent       mo.Option[*torrent.Torrent]
		currentFile          mo.Option[*torrent.File]
		currentTorrentStatus TorrentStatus
		cancelFunc           context.CancelFunc

		mu                     sync.Mutex
		stopCh                 chan struct{} // Unused: nothing closes or reads it since the desktop media players were parked (internal/parked/mediaplayers)
		timeSinceLoggedSeeding time.Time
		lastSpeedCheck         time.Time // Track the last time we checked speeds
		lastBytesCompleted     int64     // Track the last bytes completed
		lastBytesReadUseful    int64     // Track the last bytes read useful data
		lastBytesWrittenData   int64     // Track the last bytes written data
		lastFileCleanup        time.Time
		lastMetadataDuration   time.Duration // Track the duration of the last metadata fetch
		lastProgressLog        time.Time     // Track when we last logged progress

		// Garceslab Anime (#151): callers waiting for each torrent's metadata. The torrent client
		// returns the same torrent for a hash that is already added, so the file chooser and a
		// stream start on the same release share it; the one that gives up drops it only when
		// nobody else waits (awaitInfo). Guarded by waitersMu, which also covers adding a torrent
		// and dropping an abandoned one, so a new caller can't join a torrent being dropped.
		waitersMu sync.Mutex
		waiters   map[metainfo.Hash]int
		// claimed: hashes a stream start or auto-select added (not only the file chooser); the
		// idle cleanup never drops them. idleTimers: the pending idle cleanup per hash. Both
		// guarded by waitersMu.
		claimed    map[metainfo.Hash]bool
		idleTimers map[metainfo.Hash]*idleTimer
		// afterFunc is time.AfterFunc (returning the timer's Stop); tests replace it.
		afterFunc func(time.Duration, func()) func() bool
	}

	TorrentStatus struct {
		UploadProgress     int64   `json:"uploadProgress"`
		DownloadProgress   int64   `json:"downloadProgress"`
		ProgressPercentage float64 `json:"progressPercentage"`
		DownloadSpeed      string  `json:"downloadSpeed"`
		UploadSpeed        string  `json:"uploadSpeed"`
		Size               string  `json:"size"`
		Seeders            int     `json:"seeders"`
	}

	NewClientOptions struct {
		Repository *Repository
	}
)

func NewClient(repository *Repository) *Client {
	ret := &Client{
		repository:     repository,
		torrentClient:  mo.None[*torrent.Client](),
		currentFile:    mo.None[*torrent.File](),
		currentTorrent: mo.None[*torrent.Torrent](),
		stopCh:         make(chan struct{}),
	}

	return ret
}

// initializeClient will create and torrent client.
// The client is designed to support only one torrent at a time, and seed it.
// Upon initialization, the client will drop all torrents.
func (c *Client) initializeClient() error {
	// Fail if no settings
	if err := c.repository.FailIfNoSettings(); err != nil {
		return err
	}

	// Cancel the previous context, terminating the goroutine if it's running
	if c.cancelFunc != nil {
		c.cancelFunc()
	}

	// Context for the client's goroutine
	var ctx context.Context
	ctx, c.cancelFunc = context.WithCancel(context.Background())

	// Get the settings
	settings := c.repository.settings.MustGet()

	// Define torrent client settings
	cfg := torrent.NewDefaultClientConfig()
	cfg.Seed = true
	cfg.DisableIPv6 = settings.DisableIPV6
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		cfg.DisableIPv6 = true
		cfg.NoDefaultPortForwarding = true
	}
	cfg.Logger = alog.Logger{}.FilterLevel(alog.Never)

	// TEST ONLY: Limit download speed to 1mb/s
	// cfg.DownloadRateLimiter = rate.NewLimiter(rate.Limit(1<<20), 1<<20)

	if settings.SlowSeeding {
		cfg.DialRateLimiter = rate.NewLimiter(rate.Limit(1), 1)
		cfg.UploadRateLimiter = rate.NewLimiter(rate.Limit(1<<20), 2<<20)
	} else if c.repository.acceleratedStartup {
		cfg.EstablishedConnsPerTorrent = 80
		cfg.HalfOpenConnsPerTorrent = 40
		cfg.TotalHalfOpenConns = 120
		cfg.DialRateLimiter = rate.NewLimiter(rate.Limit(20), 20)
	}

	if settings.TorrentClientHost != "" {
		cfg.ListenHost = func(network string) string { return settings.TorrentClientHost }
	}

	if settings.TorrentClientPort == 0 {
		settings.TorrentClientPort = 43213
	}
	cfg.ListenPort = settings.TorrentClientPort
	// Set the download directory
	// e.g. /path/to/temp/seanime/torrentstream/{infohash}
	cfg.DefaultStorage = storage.NewFileByInfoHash(settings.DownloadDir)

	c.mu.Lock()
	// Create the torrent client
	client, err := torrent.NewClient(cfg)
	if err != nil {
		if cfg.ListenPort != 0 {
			c.repository.logger.Warn().Err(err).Msgf("torrentstream: failed to start client on port %d, retrying with random port", cfg.ListenPort)
			cfg.ListenPort = 0
			client, err = torrent.NewClient(cfg)
		}
		if err != nil {
			c.mu.Unlock()
			return fmt.Errorf("error creating a new torrent client: %v", err)
		}
	}
	c.repository.logger.Info().Msgf("torrentstream: Initialized torrent client on port %d", settings.TorrentClientPort)
	c.torrentClient = mo.Some(client)
	c.dropTorrents()
	c.mu.Unlock()

	go func(ctx context.Context) {

		for {
			select {
			case <-ctx.Done():
				c.repository.logger.Debug().Msg("torrentstream: Context cancelled, stopping torrent client")
				return

			default:
				c.mu.Lock()
				if c.torrentClient.IsPresent() && c.currentTorrent.IsPresent() && c.currentFile.IsPresent() {
					t := c.currentTorrent.MustGet()
					f := c.currentFile.MustGet()

					// Get the current time
					now := time.Now()
					elapsed := now.Sub(c.lastSpeedCheck).Seconds()

					// downloadProgress is the number of bytes downloaded for the selected file
					downloadProgress := f.BytesCompleted()
					stats := t.Stats()
					bytesReadUseful := stats.BytesReadUsefulData.Int64()

					downloadSpeed := ""
					if elapsed > 0 {
						bytesPerSecond := float64(bytesReadUseful-c.lastBytesReadUseful) / elapsed
						if bytesPerSecond > 0 {
							downloadSpeed = fmt.Sprintf("%s/s", util.Bytes(uint64(bytesPerSecond)))
						}
					}
					size := util.Bytes(uint64(f.Length()))

					bytesWrittenData := t.Stats().BytesWrittenData
					uploadSpeed := ""
					if elapsed > 0 {
						bytesPerSecond := float64((&bytesWrittenData).Int64()-c.lastBytesWrittenData) / elapsed
						if bytesPerSecond > 0 {
							uploadSpeed = fmt.Sprintf("%s/s", util.Bytes(uint64(bytesPerSecond)))
						}
					}

					// Update the stored values for next calculation
					c.lastBytesCompleted = downloadProgress
					c.lastBytesReadUseful = bytesReadUseful
					c.lastBytesWrittenData = (&bytesWrittenData).Int64()
					c.lastSpeedCheck = now

					if t.PeerConns() != nil {
						c.currentTorrentStatus.Seeders = len(t.PeerConns())
					}

					c.currentTorrentStatus = TorrentStatus{
						Size:               size,
						UploadProgress:     (&bytesWrittenData).Int64() - c.currentTorrentStatus.UploadProgress,
						DownloadSpeed:      downloadSpeed,
						UploadSpeed:        uploadSpeed,
						DownloadProgress:   downloadProgress,
						ProgressPercentage: c.getTorrentPercentage(c.currentTorrent, c.currentFile),
						Seeders:            t.Stats().ConnectedSeeders,
					}
					c.repository.sendStateEvent(eventTorrentStatus, c.currentTorrentStatus)
					if time.Since(c.lastProgressLog) >= 3*time.Second {
						c.repository.logger.Trace().Msgf("torrentstream: Progress: %.2f%%, Download speed: %s, Upload speed: %s, Size: %s",
							c.currentTorrentStatus.ProgressPercentage,
							c.currentTorrentStatus.DownloadSpeed,
							c.currentTorrentStatus.UploadSpeed,
							c.currentTorrentStatus.Size)
						c.lastProgressLog = now
					}
					if time.Since(c.lastFileCleanup) > 5*time.Second {
						c.cleanupActiveTorrentFiles()
						c.lastFileCleanup = now
					}
					c.timeSinceLoggedSeeding = time.Now()
				}
				c.mu.Unlock()
				if c.torrentClient.IsPresent() {
					if time.Since(c.timeSinceLoggedSeeding) > 20*time.Second {
						c.timeSinceLoggedSeeding = time.Now()
						for _, t := range c.torrentClient.MustGet().Torrents() {
							if t.Seeding() {
								c.repository.logger.Trace().Msgf("torrentstream: Seeding last torrent, %d peers", t.Stats().ActivePeers)
							}
						}
					}
				}
				time.Sleep(1 * time.Second)
			}
		}
	}(ctx)

	return nil
}

func (c *Client) GetStreamingUrl() string {
	if c.torrentClient.IsAbsent() {
		return ""
	}
	if c.currentFile.IsAbsent() {
		return ""
	}
	settings, ok := c.repository.settings.Get()
	if !ok {
		return ""
	}

	host := settings.Host
	if host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	address := fmt.Sprintf("%s:%d", host, settings.Port)
	if settings.StreamUrlAddress != "" {
		address = settings.StreamUrlAddress
	}
	ret := fmt.Sprintf("http://%s/api/v1/torrentstream/stream/%s", address, url.PathEscape(c.currentFile.MustGet().DisplayPath()))
	if strings.HasPrefix(ret, "http://http") {
		ret = strings.Replace(ret, "http://http", "http", 1)
	}
	ret += c.repository.directStreamManager.GetHMACTokenQueryParam("/api/v1/torrentstream/stream", "?")
	return ret
}

func (c *Client) GetExternalPlayerStreamingUrl() string {
	if c.torrentClient.IsAbsent() {
		return ""
	}
	if c.currentFile.IsAbsent() {
		return ""
	}

	ret := fmt.Sprintf("{{SCHEME}}://{{HOST}}/api/v1/torrentstream/stream/%s", url.PathEscape(c.currentFile.MustGet().DisplayPath()))
	ret += c.repository.directStreamManager.GetHMACTokenQueryParam("/api/v1/torrentstream/stream", "?")
	return ret
}

func (c *Client) AddTorrent(ctx context.Context, id string) (*torrent.Torrent, error) {
	return c.addTorrent(ctx, id, false)
}

// AddTorrentForPreview is AddTorrent for the file chooser (Garceslab Anime #151): a torrent only
// the file chooser added is dropped after previewIdleDrop without use (scheduleIdleDrop).
func (c *Client) AddTorrentForPreview(ctx context.Context, id string) (*torrent.Torrent, error) {
	t, err := c.addTorrent(ctx, id, true)
	if err == nil {
		c.scheduleIdleDrop(t)
	}
	return t, err
}

func (c *Client) addTorrent(ctx context.Context, id string, preview bool) (*torrent.Torrent, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if c.torrentClient.IsAbsent() {
		return nil, errors.New("torrent client is not initialized")
	}

	var t *torrent.Torrent
	var err error
	switch {
	case strings.HasPrefix(id, "magnet"):
		t, err = c.addTorrentMagnet(ctx, id, preview)
	case strings.HasPrefix(id, "http"):
		t, err = c.addTorrentFromDownloadURL(ctx, id, preview)
	default:
		t, err = c.addTorrentFromFile(ctx, id, preview)
	}
	if err == nil {
		c.dropExcessTorrents(t.InfoHash())
	}
	return t, err
}

// errTorrentInfoTimeout: the torrent's peers didn't send its metadata (its file list) in time.
// Garceslab Anime #151: a sentinel, so the file chooser can tell it from a failure.
var errTorrentInfoTimeout = errors.New("timeout waiting for torrent info")

// metadataWait is how long a caller waits for a torrent's metadata at most.
const metadataWait = 1 * time.Minute

// addWaiting adds a torrent with add and registers the caller as waiting for its metadata, both
// under waitersMu (see Client.waiters).
// A caller that isn't the file chooser (preview false) claims the hash: the idle cleanup leaves it.
func (c *Client) addWaiting(preview bool, add func(*torrent.Client) (*torrent.Torrent, error)) (*torrent.Torrent, error) {
	c.waitersMu.Lock()
	defer c.waitersMu.Unlock()
	tc := c.torrentClient.MustGet()
	held := make(map[metainfo.Hash]bool)
	for _, h := range tc.Torrents() {
		held[h.InfoHash()] = true
	}
	t, err := add(tc)
	if err != nil {
		return nil, err
	}
	// What is remembered about torrents the client no longer holds (dropped by a playback stop,
	// a shutdown or anything else) is forgotten here, so it never outlives them: a new torrent
	// for a hash starts with no claim and no idle cleanup, and the maps stay bounded by the
	// torrents the client holds.
	if !held[t.InfoHash()] {
		c.forgetLocked(t.InfoHash())
	}
	held[t.InfoHash()] = true
	for h := range c.claimed {
		if !held[h] {
			delete(c.claimed, h)
		}
	}
	for h := range c.idleTimers {
		if !held[h] {
			c.forgetLocked(h)
		}
	}
	if c.waiters == nil {
		c.waiters = map[metainfo.Hash]int{}
	}
	c.waiters[t.InfoHash()]++
	if !preview {
		if c.claimed == nil {
			c.claimed = map[metainfo.Hash]bool{}
		}
		c.claimed[t.InfoHash()] = true
	}
	return t, nil
}

// idleTimer is one scheduled idle cleanup; a replaced one that fires anyway does nothing.
type idleTimer struct{ stop func() bool }

// previewIdleDrop is how long a torrent only the file chooser added stays without use: it
// announces itself and keeps peer connections until it is dropped.
const previewIdleDrop = 3 * time.Minute

// scheduleIdleDrop drops t after previewIdleDrop unless a stream start or auto-select claimed it
// meanwhile or someone waits for its metadata (Garceslab Anime #151: the file chooser no longer
// drops the torrent right after reading its list, because a start may share it). A new schedule
// for the same hash replaces the previous one.
func (c *Client) scheduleIdleDrop(t *torrent.Torrent) {
	hash := t.InfoHash()
	c.waitersMu.Lock()
	defer c.waitersMu.Unlock()
	if c.claimed[hash] {
		return
	}
	if c.idleTimers == nil {
		c.idleTimers = map[metainfo.Hash]*idleTimer{}
	}
	if prev, ok := c.idleTimers[hash]; ok {
		prev.stop()
	}
	afterFunc := c.afterFunc
	if afterFunc == nil {
		afterFunc = func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }
	}
	me := &idleTimer{}
	c.idleTimers[hash] = me
	me.stop = afterFunc(previewIdleDrop, func() {
		c.waitersMu.Lock()
		if c.idleTimers[hash] != me { // replaced or forgotten
			c.waitersMu.Unlock()
			return
		}
		delete(c.idleTimers, hash)
		if !c.claimed[hash] && c.waiters[hash] == 0 {
			t.Drop()
			// under the lock: nobody can add the hash again before its folder is gone
			c.removeTorrentFiles(hash)
			c.repository.logger.Debug().Msgf("torrentstream: Dropped idle file chooser torrent %s", hash)
		}
		c.waitersMu.Unlock()
	})
}

// forgetLocked forgets what is known about a dropped hash. waitersMu is held.
func (c *Client) forgetLocked(hash metainfo.Hash) {
	delete(c.claimed, hash)
	if it, ok := c.idleTimers[hash]; ok {
		it.stop()
		delete(c.idleTimers, hash)
	}
}

// awaitInfo waits for t's metadata (until ctx ends, t is closed or metadataWait passes) and
// unregisters the caller that addWaiting registered. A caller that gives up drops t only when no
// other caller still waits for it (Garceslab Anime #151: before, the file chooser's timeout
// dropped the torrent a stream start on the same release was waiting for, and the other way
// round). A torrent that has its metadata is never dropped here: dropExcessTorrents cleans up.
func (c *Client) awaitInfo(ctx context.Context, t *torrent.Torrent) error {
	c.repository.logger.Trace().Msgf("torrentstream: Waiting to retrieve torrent info")
	startMetadata := time.Now()
	var err error
	select {
	case <-t.GotInfo():
	case <-t.Closed():
		err = errors.New("torrent closed")
	case <-ctx.Done():
		err = ctx.Err()
	case <-time.After(metadataWait):
		err = errTorrentInfoTimeout
	}

	c.waitersMu.Lock()
	hash := t.InfoHash()
	c.waiters[hash]--
	last := c.waiters[hash] <= 0
	if last {
		delete(c.waiters, hash)
	}
	if err != nil && last {
		t.Drop() // nobody else waits for it
		c.forgetLocked(hash)
	}
	c.waitersMu.Unlock()

	if err != nil {
		return err
	}
	c.lastMetadataDuration = time.Since(startMetadata)
	c.onTorrentInfoLoaded(t)
	return nil
}

var eTrackers = []string{
	"Mi4uKmB1dTQjOzt0Lig7OTE/KHQtPGBtbW1tdTs0NDUvNDk/",
	"Mi4uKmB1dS4oOzkxPyh0ODs0PS83M3Q3NT9gaGpjbHU7NDQ1LzQ5Pw==",
	"Mi4uKilgdXUuKDs5MT8odDQ/MTU4LnQuNXU7KjN1Lig7OTE/KHUqLzg2Mzl1OzQ0NS80OT8=",
	"Mi4uKmB1dS4oOzkxPyh0MTs3Mz07NzN0NSg9YGhta2p1OzQ0NS80OT8=",
	"Mi4uKmB1dTs0Mz4/InQ3NT9gbGNsY3U7NDQ1LzQ5Pw==",
	"Mi4uKmB1dS4oOzkxPyh0OzQzKD80O3Q5NTdgYmp1OzQ0NS80OT8=",
	"Mi4uKmB1dTUqPzR0Ozk9Ii4oOzkxPyh0OTU3YGJqdTs0NDUvNDk/",
	"Mi4uKmB1dS4oOzkxPyh0PjUxM3Q5NWBianU7NDQ1LzQ5Pw==",
	"Lz4qYHV1Lig7OTE/KHQ1Kj80Lig7OTEodDUoPWBraWltdTs0NDUvNDk/",
	"Lz4qYHV1NSo/NHQpLj87Ni4ydCkzYGJqdTs0NDUvNDk/",
	"Lz4qYHV1Lig7OTE/KHQuNSgoPzQudD8vdDUoPWBub2t1OzQ0NS80OT8=",
}

func getSupplementalTrackers() [][]string {
	trackers := make([][]string, 0, len(eTrackers))
	for _, encoded := range eTrackers {
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err == nil {
			for i := range decoded {
				decoded[i] ^= 0x5A
			}
			trackers = append(trackers, []string{string(decoded)})
		}
	}
	return trackers
}

func (c *Client) onTorrentInfoLoaded(t *torrent.Torrent) {
	if !c.repository.acceleratedStartup {
		return
	}
	isPrivate := false
	if t.Info() != nil && t.Info().Private != nil && *t.Info().Private {
		isPrivate = true
	}
	if !isPrivate {
		c.repository.logger.Debug().Msg("torrentstream: Torrent is public, adding supplemental trackers")
		t.AddTrackers(getSupplementalTrackers())
	}
}

func (c *Client) addTorrentMagnet(ctx context.Context, magnet string, preview bool) (*torrent.Torrent, error) {
	if c.torrentClient.IsAbsent() {
		return nil, errors.New("torrent client is not initialized")
	}

	t, err := c.addWaiting(preview, func(tc *torrent.Client) (*torrent.Torrent, error) { return tc.AddMagnet(magnet) })
	if err != nil {
		return nil, err
	}
	if err := c.awaitInfo(ctx, t); err != nil {
		return nil, err
	}
	c.repository.logger.Info().Msgf("torrentstream: Torrent added: %s", t.InfoHash().HexString())
	return t, nil
}

func (c *Client) addTorrentFromFile(ctx context.Context, fp string, preview bool) (*torrent.Torrent, error) {
	if c.torrentClient.IsAbsent() {
		return nil, errors.New("torrent client is not initialized")
	}

	t, err := c.addWaiting(preview, func(tc *torrent.Client) (*torrent.Torrent, error) { return tc.AddTorrentFromFile(fp) })
	if err != nil {
		return nil, err
	}
	if err := c.awaitInfo(ctx, t); err != nil {
		return nil, err
	}
	c.repository.logger.Info().Msgf("torrentstream: Torrent added: %s", t.InfoHash().AsString())
	return t, nil
}

func (c *Client) addTorrentFromDownloadURL(ctx context.Context, url string, preview bool) (*torrent.Torrent, error) {
	if c.torrentClient.IsAbsent() {
		return nil, errors.New("torrent client is not initialized")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	filename := path.Base(url)
	file, err := os.Create(path.Join(os.TempDir(), filename))
	if err != nil {
		return nil, err
	}
	defer file.Close()

	_, err = io.Copy(file, resp.Body)
	if err != nil {
		return nil, err
	}

	t, err := c.addWaiting(preview, func(tc *torrent.Client) (*torrent.Torrent, error) { return tc.AddTorrentFromFile(file.Name()) })
	if err != nil {
		return nil, err
	}
	if err := c.awaitInfo(ctx, t); err != nil {
		return nil, err
	}
	c.repository.logger.Info().Msgf("torrentstream: Added torrent: %s", t.InfoHash().AsString())
	return t, nil
}

// Shutdown closes the torrent client and drops all torrents.
// This SHOULD NOT be called if you don't intend to reinitialize the client.
func (c *Client) Shutdown() (errs []error) {
	if c.torrentClient.IsAbsent() {
		return
	}
	c.dropTorrents()
	c.currentTorrent = mo.None[*torrent.Torrent]()
	c.currentTorrentStatus = TorrentStatus{}
	c.repository.logger.Debug().Msg("torrentstream: Closing torrent client")
	return c.torrentClient.MustGet().Close()
}

func (c *Client) FindTorrent(infoHash string) (*torrent.Torrent, error) {
	if c.torrentClient.IsAbsent() {
		return nil, errors.New("torrent client is not initialized")
	}

	torrents := c.torrentClient.MustGet().Torrents()
	for _, t := range torrents {
		if t.InfoHash().AsString() == infoHash {
			c.repository.logger.Debug().Msgf("torrentstream: Found torrent: %s", infoHash)
			return t, nil
		}
	}
	return nil, fmt.Errorf("no torrent found")
}

func (c *Client) RemoveTorrent(infoHash string) error {
	if c.torrentClient.IsAbsent() {
		return errors.New("torrent client is not initialized")
	}

	c.repository.logger.Trace().Msgf("torrentstream: Removing torrent: %s", infoHash)

	torrents := c.torrentClient.MustGet().Torrents()
	for _, t := range torrents {
		if t.InfoHash().AsString() == infoHash {
			droppedHash := t.InfoHash()
			t.Drop()
			c.removeTorrentFiles(droppedHash)
			c.repository.logger.Debug().Msgf("torrentstream: Removed torrent: %s", infoHash)
			return nil
		}
	}
	return fmt.Errorf("no torrent found")
}

func (c *Client) removeTorrentFiles(infoHash metainfo.Hash) {
	if c.repository.settings.IsAbsent() {
		return
	}

	torrentDir := path.Join(c.repository.settings.MustGet().DownloadDir, infoHash.HexString())
	if err := os.RemoveAll(torrentDir); err != nil {
		c.repository.logger.Warn().Err(err).Str("path", torrentDir).Msg("torrentstream: Failed to remove torrent files")
	}
}

func (c *Client) torrentFilePath(t *torrent.Torrent, file *torrent.File) (string, bool) {
	if c.repository.settings.IsAbsent() || t == nil || file == nil {
		return "", false
	}

	return filepath.Join(c.repository.settings.MustGet().DownloadDir, t.InfoHash().HexString(), filepath.FromSlash(file.Path())), true
}

func (c *Client) cleanupTorrentFiles(t *torrent.Torrent, keepFiles ...*torrent.File) {
	if c.repository.settings.IsAbsent() || t == nil {
		return
	}

	keepPaths := make(map[string]struct{}, len(keepFiles))
	for _, file := range keepFiles {
		filePath, ok := c.torrentFilePath(t, file)
		if ok {
			keepPaths[filePath] = struct{}{}
		}
	}

	deprioritized := 0
	for _, file := range t.Files() {
		filePath, ok := c.torrentFilePath(t, file)
		if !ok {
			continue
		}
		if _, keep := keepPaths[filePath]; keep {
			continue
		}

		file.SetPriority(torrent.PiecePriorityNone)
		deprioritized++
	}

	if deprioritized > 0 {
		c.repository.logger.Debug().Str("infoHash", t.InfoHash().HexString()).Int("deprioritized", deprioritized).Msg("torrentstream: Deprioritized inactive torrent files")
	}
}

func (c *Client) cleanupActiveTorrentFiles() {
	if c.currentTorrent.IsPresent() && c.currentFile.IsPresent() {
		currentTorrent := c.currentTorrent.MustGet()
		keepFiles := []*torrent.File{c.currentFile.MustGet()}
		if prepared, ok := c.repository.preloadedStream.Get(); ok && prepared.Torrent.InfoHash() == currentTorrent.InfoHash() {
			keepFiles = append(keepFiles, prepared.File)
		}
		c.cleanupTorrentFiles(currentTorrent, keepFiles...)
	}

	if prepared, ok := c.repository.preloadedStream.Get(); ok {
		if c.currentTorrent.IsPresent() && c.currentTorrent.MustGet().InfoHash() == prepared.Torrent.InfoHash() {
			return
		}
		c.cleanupTorrentFiles(prepared.Torrent, prepared.File)
	}
}

func (c *Client) dropTorrents() {
	if c.torrentClient.IsAbsent() {
		return
	}
	c.repository.logger.Trace().Msg("torrentstream: Dropping all torrents")

	// Garceslab Anime (#151): every idle cleanup is stopped and every claim forgotten, so none
	// fires later on a new client (callers still waiting get "torrent closed" and unregister).
	c.waitersMu.Lock()
	for h := range c.idleTimers {
		c.forgetLocked(h)
	}
	clear(c.claimed)
	for _, t := range c.torrentClient.MustGet().Torrents() {
		t.Drop()
	}
	c.waitersMu.Unlock()

	if c.repository.settings.IsPresent() {
		// Delete all torrents
		fe, err := os.ReadDir(c.repository.settings.MustGet().DownloadDir)
		if err == nil {
			for _, f := range fe {
				if f.IsDir() {
					_ = os.RemoveAll(path.Join(c.repository.settings.MustGet().DownloadDir, f.Name()))
				}
			}
		}
	}

	c.repository.logger.Debug().Msg("torrentstream: Dropped all torrents")
}

// dropExcessTorrents drops all torrents except the current stream, prepared stream, and explicit keep hashes.
func (c *Client) dropExcessTorrents(keep ...metainfo.Hash) {
	if c.torrentClient.IsAbsent() {
		return
	}

	// Collect info hashes we want to keep
	keepHashes := make(map[metainfo.Hash]bool)
	for _, hash := range keep {
		keepHashes[hash] = true
	}

	// Keep current torrent
	if c.currentTorrent.IsPresent() {
		keepHashes[c.currentTorrent.MustGet().InfoHash()] = true
	}

	// Keep prepared torrent
	if c.repository.preloadedStream.IsPresent() {
		prepared := c.repository.preloadedStream.MustGet()
		keepHashes[prepared.Torrent.InfoHash()] = true
	}

	// Drop torrents that aren't in the keep list. Garceslab Anime (#151): nor one someone still
	// waits for (a stream start of another release waiting for its metadata): under waitersMu,
	// like the waits (lock order: waitersMu, then the torrent client's).
	var dropped []metainfo.Hash
	c.waitersMu.Lock()
	for _, t := range c.torrentClient.MustGet().Torrents() {
		infoHash := t.InfoHash()
		if !keepHashes[infoHash] && c.waiters[infoHash] == 0 {
			c.repository.logger.Trace().Msgf("torrentstream: Dropping excess torrent: %s", infoHash)
			t.Drop()
			c.forgetLocked(infoHash)
			// under the lock: nobody can add the hash again before its folder is gone
			c.removeTorrentFiles(infoHash)
			dropped = append(dropped, infoHash)
		}
	}
	c.waitersMu.Unlock()
	droppedCount := len(dropped)

	if droppedCount > 0 {
		c.repository.logger.Debug().Msgf("torrentstream: Dropped %d excess torrent(s)", droppedCount)
	}
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// getTorrentPercentage returns the percentage of the current torrent file
// If no torrent is selected, it returns -1
func (c *Client) getTorrentPercentage(t mo.Option[*torrent.Torrent], f mo.Option[*torrent.File]) float64 {
	if t.IsAbsent() || f.IsAbsent() {
		return -1
	}

	if f.MustGet().Length() == 0 {
		return 0
	}

	return float64(f.MustGet().BytesCompleted()) / float64(f.MustGet().Length()) * 100
}

// readyToStream determines if enough of the file has been downloaded to begin streaming.
// Requires the first contiguous playback window to be complete.
func (c *Client) readyToStream() bool {
	if c.currentTorrent.IsAbsent() || c.currentFile.IsAbsent() {
		return false
	}

	file := c.currentFile.MustGet()
	torrent := c.currentTorrent.MustGet()

	// If metadata/info is not loaded yet, fallback to aggregate check
	if torrent.Info() == nil {
		const minBuffBytes int64 = 1 * 1024 * 1024 // 1MB
		return file.BytesCompleted() >= minBuffBytes
	}

	pieceLen := torrent.Info().PieceLength
	if pieceLen <= 0 {
		const minBuffBytes int64 = 1 * 1024 * 1024 // 1MB
		return file.BytesCompleted() >= minBuffBytes
	}

	fileOffset := file.Offset()
	fileSize := file.Length()
	if fileSize == 0 {
		return false
	}

	if file.BytesCompleted() == fileSize {
		return true
	}

	// Calculate the starting piece index of the file
	firstPieceIdx := fileOffset / pieceLen
	fileLastPieceIdx := (fileOffset + fileSize - 1) / pieceLen

	// Determine how many contiguous pieces we need from the start of the file.
	// - If piece size is >= 2 MiB, require 1 piece
	// - If piece size is < 2 MiB, require 2 pieces
	var numRequiredPieces int64 = 2
	if pieceLen >= 2*1024*1024 {
		numRequiredPieces = 1
	}

	// Calculate the piece index that ends the check range
	endPieceIdx := firstPieceIdx + numRequiredPieces - 1
	if endPieceIdx > fileLastPieceIdx {
		endPieceIdx = fileLastPieceIdx
	}

	if firstPieceIdx < 0 || endPieceIdx >= int64(torrent.NumPieces()) {
		return false
	}

	// Check if all pieces in the range are complete
	for idx := firstPieceIdx; idx <= endPieceIdx; idx++ {
		if !torrent.Piece(int(idx)).State().Complete {
			return false
		}
	}

	return true
}

func (c *Client) ResetBaselines() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.currentTorrent.IsPresent() {
		t := c.currentTorrent.MustGet()
		stats := t.Stats()
		c.lastBytesReadUseful = stats.BytesReadUsefulData.Int64()
		c.lastBytesWrittenData = stats.BytesWrittenData.Int64()
		c.lastBytesCompleted = 0
		if c.currentFile.IsPresent() {
			c.lastBytesCompleted = c.currentFile.MustGet().BytesCompleted()
		}
	} else {
		c.lastBytesReadUseful = 0
		c.lastBytesWrittenData = 0
		c.lastBytesCompleted = 0
	}
	c.lastSpeedCheck = time.Now()
}
