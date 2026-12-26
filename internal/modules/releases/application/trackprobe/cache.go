package trackprobe

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultCacheTTL: a file in a torrent never changes, so results are kept long.
const DefaultCacheTTL = 180 * 24 * time.Hour

// Cache keeps probe results on disk, one small JSON file per probed file
// (named by a hash of the key, so no release or file name is in the path).
type Cache struct {
	dir string
	ttl time.Duration
	now func() time.Time
	mu  sync.Mutex
}

// CacheVersion is the schema of the cache entries.
//
//   - v1 (no "version" field): languages, name and forced flag per track.
//   - v2: also the track number, CodecID and subtitle kind.
//   - v3 (Garceslab Anime): also the file's duration (DurationMs, 0 = the
//     header has none).
//
// A v1 entry is still returned by Get, as it was: auto-select only needs the
// languages, and reading the header again would cost a debrid link and Range
// requests for nothing. It comes back with Tracks.CodecsUnknown set, so a
// caller that needs codecs (subtitle translation) can probe the file again
// and Put the v2 result over it. v1 entries also expire after the TTL.
//
//   - v4 (Garceslab Anime #100): also the first video track (codec, CodecPrivate, size) and
//     the audio channels, for the device-aware ranking. Older entries come back with
//     Tracks.VideoUnknown set: their files rank as "fit unknown" until probed again.
//
// v1 and v2 entries come back with Tracks.DurationUnknown set: they never
// looked for the duration. Auto-select's "same work?" check probes such a file
// again when it needs its length and Puts the v3 result over it; everything
// else reads them as before.
const CacheVersion = 4

type cacheEntry struct {
	Version  int     `json:"version,omitempty"` // 0 = v1
	Key      string  `json:"key"`
	ProbedAt int64   `json:"probedAt"`
	Tracks   *Tracks `json:"tracks"`
}

// version returns the entry's schema version (entries without one are v1).
func (e cacheEntry) version() int {
	if e.Version <= 0 {
		return 1
	}
	return e.Version
}

// NewCache returns a cache in dir ("" = memory-less no-op cache).
func NewCache(dir string, ttl time.Duration) *Cache {
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	return &Cache{dir: dir, ttl: ttl, now: time.Now}
}

// Key builds the cache key of one file of a torrent at a debrid provider.
func Key(provider, infoHash, filePath string) string {
	return strings.ToLower(provider) + "|" + strings.ToLower(infoHash) + "|" + filePath
}

func (c *Cache) path(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:16])+".json")
}

// Get returns the cached tracks of key, if fresh.
func (c *Cache) Get(key string) (*Tracks, bool) {
	if c == nil || c.dir == "" {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.path(key)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	var e cacheEntry
	if json.Unmarshal(b, &e) != nil || e.Key != key || e.Tracks == nil {
		return nil, false
	}
	if c.now().Sub(time.Unix(e.ProbedAt, 0)) > c.ttl {
		_ = os.Remove(p)
		return nil, false
	}
	// v1 entries have no codecs. An entry newer than this build (after a
	// downgrade) is read with the fields this build knows.
	e.Tracks.CodecsUnknown = e.version() < 2
	e.Tracks.DurationUnknown = e.version() < 3
	e.Tracks.VideoUnknown = e.version() < 4
	return e.Tracks, true
}

// Put stores the tracks of key.
func (c *Cache) Put(key string, tracks *Tracks) error {
	if c == nil || c.dir == "" || tracks == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	version := CacheVersion
	switch {
	case tracks.CodecsUnknown:
		// Tracks that came from a v1 entry must not be passed off as v2.
		version = 1
	case tracks.DurationUnknown:
		// Nor tracks from a v2 entry as v3 (their duration was never read).
		version = 2
	case tracks.VideoUnknown:
		// Nor tracks from a v3 entry as v4 (their video track was never kept).
		version = 3
	}
	b, err := json.Marshal(cacheEntry{Version: version, Key: key, ProbedAt: c.now().Unix(), Tracks: tracks})
	if err != nil {
		return err
	}
	p := c.path(key)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
