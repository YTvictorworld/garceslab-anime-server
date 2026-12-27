package torbox

// Garceslab Anime: file lists of cached torrents, answered from TorBox's cache (issue #43).
//
// Auto-select needs the file list of a torrent to pick the episode file. TorBox's
// /torrents/torrentinfo reads the metadata from the BitTorrent swarm ("expect it to take some
// time", per the API reference), while /torrents/checkcached with list_files=true returns the
// file list of every cached hash in one fast batched call. The instant-availability check
// already makes that call for all search results, so its answer is kept here per info hash and
// reused by the candidate check, the probe and the final add. torrentinfo is only a fallback
// for hashes TorBox has no cache for, with a short timeout.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	debrid "seanime/internal/modules/debrid/contracts"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// fileListTTL is how long a cached torrent's file list is reused. TorBox caches its own
	// checkcached answers for an hour.
	fileListTTL = 30 * time.Minute
	// fileListMissTTL is how long "TorBox has no cache for this hash" is remembered.
	fileListMissTTL = 2 * time.Minute
	// fileListMaxEntries bounds the memory used by the cache.
	fileListMaxEntries = 4000
	// checkCachedTimeout bounds one checkcached call.
	checkCachedTimeout = 10 * time.Second
	// torrentInfoSwarmTimeout is the seconds TorBox may spend reading the swarm in the
	// torrentinfo fallback; torrentInfoTimeout bounds the whole request.
	torrentInfoSwarmTimeout = 8
	torrentInfoTimeout      = 10 * time.Second
	// checkCachedBatch is the number of hashes per checkcached GET ("around 100", API reference).
	checkCachedBatch = 100
)

type (
	// cachedItem is one element of checkcached?format=list&list_files=true.
	cachedItem struct {
		Name  string           `json:"name"`
		Hash  string           `json:"hash"`
		Size  int64            `json:"size"`
		Files []cachedItemFile `json:"files"`
	}

	cachedItemFile struct {
		ID        int    `json:"id"`
		Name      string `json:"name"` // full path in the torrent, e.g. "Show/Show - 01.mkv"
		Size      int64  `json:"size"`
		ShortName string `json:"short_name"`
	}

	fileListEntry struct {
		info *debrid.TorrentInfo // nil: TorBox has no cache for the hash
		at   time.Time
	}

	fileListCache struct {
		mu      sync.Mutex
		entries map[string]fileListEntry
		now     func() time.Time
	}
)

func newFileListCache() *fileListCache {
	return &fileListCache{entries: map[string]fileListEntry{}, now: time.Now}
}

func normHash(h string) string { return strings.ToLower(strings.TrimSpace(h)) }

// get returns (info, true) for a fresh hit, (nil, true) for a fresh "not cached", and
// (nil, false) when nothing fresh is known.
func (c *fileListCache) get(hash string) (*debrid.TorrentInfo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[normHash(hash)]
	if !ok {
		return nil, false
	}
	ttl := fileListTTL
	if e.info == nil {
		ttl = fileListMissTTL
	}
	if c.now().Sub(e.at) > ttl {
		delete(c.entries, normHash(hash))
		return nil, false
	}
	return copyInfo(e.info), true
}

func (c *fileListCache) put(hash string, info *debrid.TorrentInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if len(c.entries) >= fileListMaxEntries {
		c.evictLocked(now)
	}
	c.entries[normHash(hash)] = fileListEntry{info: copyInfo(info), at: now}
}

// evictLocked drops expired entries, then the oldest ones until there is room.
func (c *fileListCache) evictLocked(now time.Time) {
	for k, e := range c.entries {
		if now.Sub(e.at) > fileListTTL {
			delete(c.entries, k)
		}
	}
	for len(c.entries) >= fileListMaxEntries {
		oldestK, oldestT := "", now
		for k, e := range c.entries {
			if oldestK == "" || e.at.Before(oldestT) {
				oldestK, oldestT = k, e.at
			}
		}
		delete(c.entries, oldestK)
	}
}

// fileSize returns the size of the file with this ID in the cached list of hash (0 if unknown).
func (c *fileListCache) fileSize(hash, fileId string) int64 {
	info, ok := c.get(hash)
	if !ok || info == nil {
		return 0
	}
	for _, f := range info.Files {
		if f.ID == fileId {
			return f.Size
		}
	}
	return 0
}

func copyInfo(info *debrid.TorrentInfo) *debrid.TorrentInfo {
	if info == nil {
		return nil
	}
	cp := *info
	cp.Files = make([]*debrid.TorrentItemFile, len(info.Files))
	for i, f := range info.Files {
		fc := *f
		cp.Files[i] = &fc
	}
	return &cp
}

func (t *TorBox) fileLists() *fileListCache {
	t.fileListsOnce.Do(func() {
		if t.fileListsCache == nil {
			t.fileListsCache = newFileListCache()
		}
	})
	return t.fileListsCache
}

// checkCachedFiles asks TorBox which of hashes are cached, with their file lists, in batches of
// checkCachedBatch, and remembers every answer (hits and misses). The result is keyed by the
// hash as given in hashes.
func (t *TorBox) checkCachedFiles(ctx context.Context, hashes []string) (map[string]*debrid.TorrentInfo, error) {
	ret := make(map[string]*debrid.TorrentInfo)
	cache := t.fileLists()
	var firstErr error
	for i := 0; i < len(hashes); i += checkCachedBatch {
		end := min(i+checkCachedBatch, len(hashes))
		batch := hashes[i:end]

		q := url.Values{}
		q.Set("hash", strings.Join(batch, ","))
		q.Set("format", "list")
		q.Set("list_files", "true")
		cctx, cancel := context.WithTimeout(ctx, checkCachedTimeout)
		resp, err := t.doQueryCtx(cctx, "GET", t.baseUrl+"/torrents/checkcached?"+q.Encode(), nil, "application/json")
		cancel()
		if err != nil {
			if firstErr == nil {
				firstErr = cleanErr(err)
			}
			continue // nothing learnt about this batch: don't record misses
		}

		var items []*cachedItem
		if resp.Data != nil { // nothing cached: data is null or empty
			b, _ := json.Marshal(resp.Data)
			if err := json.Unmarshal(b, &items); err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("debrid: could not parse the cache check")
				}
				continue
			}
		}
		found := make(map[string]*debrid.TorrentInfo, len(items))
		for _, it := range items {
			if it == nil || it.Hash == "" {
				continue
			}
			found[normHash(it.Hash)] = cachedItemToInfo(it)
		}
		// Only cached hashes are returned: a missing hash is not cached.
		for _, h := range batch {
			info := found[normHash(h)]
			cache.put(h, info)
			if info != nil {
				ret[h] = copyInfo(info)
			}
		}
	}
	return ret, firstErr
}

func cachedItemToInfo(it *cachedItem) *debrid.TorrentInfo {
	files := make([]*TorrentInfoFile, 0, len(it.Files))
	for _, f := range it.Files {
		files = append(files, &TorrentInfoFile{Name: f.Name, Size: f.Size})
	}
	return toDebridTorrentInfo(&TorrentInfo{Name: it.Name, Hash: it.Hash, Size: it.Size, Files: files})
}

// torrentInfoFromSwarm is the slow fallback: TorBox reads the torrent's metadata from the
// BitTorrent network. Bounded by torrentInfoTimeout.
func (t *TorBox) torrentInfoFromSwarm(ctx context.Context, hash string) (*debrid.TorrentInfo, error) {
	q := url.Values{}
	q.Set("hash", hash)
	q.Set("timeout", strconv.Itoa(torrentInfoSwarmTimeout))
	q.Set("use_cache_lookup", "true")
	ctx, cancel := context.WithTimeout(ctx, torrentInfoTimeout)
	defer cancel()
	resp, err := t.doQueryCtx(ctx, "GET", t.baseUrl+"/torrents/torrentinfo?"+q.Encode(), nil, "application/json")
	if err != nil {
		err = cleanErr(err)
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("debrid: torrent info timed out after %s: %w", torrentInfoTimeout, err)
		}
		return nil, fmt.Errorf("debrid: Failed to get torrent info: %w", err)
	}

	// DEVNOTE: Handle incorrect TorBox API response
	data, ok := resp.Data.(map[string]interface{})
	if ok {
		if inner, ok := data["data"]; ok {
			innerMap, ok := inner.(map[string]interface{})
			if !ok {
				return nil, fmt.Errorf("debrid: Failed to parse response")
			}
			data = innerMap
		}
	}
	b, _ := json.Marshal(data)
	var torrent TorrentInfo
	if err := json.Unmarshal(b, &torrent); err != nil {
		return nil, fmt.Errorf("debrid: Failed to parse torrent: %w", debrid.ErrUnexpectedAnswer)
	}
	return toDebridTorrentInfo(&torrent), nil
}

// matchFile finds the account torrent's file that fileId (TorrentItemFile.ID: the file's path
// in the torrent, or its base name for older callers) names. Positions are never used: the
// order of files can differ between checkcached, torrentinfo and mylist. It matches the path
// first (either side may lack the torrent's root folder), then the base name; when several
// files still match, the size from the cached file list decides.
func (t *TorBox) matchFile(tr *Torrent, fileId string) *File {
	if tr == nil || fileId == "" {
		return nil
	}
	want := strings.TrimPrefix(fileId, "/")
	var byPath, byName []*File
	for _, f := range tr.Files {
		if f == nil {
			continue
		}
		name := strings.TrimPrefix(f.Name, "/")
		if strings.Contains(want, "/") && (name == want || strings.HasSuffix(name, "/"+want) || strings.HasSuffix(want, "/"+name)) {
			byPath = append(byPath, f)
			continue
		}
		base := path.Base(want)
		if f.ShortName == base || path.Base(name) == base || name == want {
			byName = append(byName, f)
		}
	}
	cands := byPath
	if len(cands) == 0 {
		cands = byName
	}
	if len(cands) > 1 {
		if size := t.fileLists().fileSize(tr.Hash, fileId); size > 0 {
			var sized []*File
			for _, f := range cands {
				if int64(f.Size) == size {
					sized = append(sized, f)
				}
			}
			if len(sized) > 0 {
				cands = sized
			}
		}
	}
	if len(cands) == 0 {
		return nil
	}
	return cands[0]
}

// swarmUnavailable marks a failed swarm lookup as debrid.ErrFileListUnavailable, so the stream
// start can add the torrent and read its files from the account instead (issue: uncached
// releases couldn't be played when TorBox couldn't read their metadata in time).
//
// Garceslab Anime (#151): only a lookup that ran out of time or TorBox's own failure answer
// (HTTP 200, "success": false: it couldn't read the metadata from the swarm) means "not
// available yet". An HTTP error (5xx, 404…), a refused connection or a missing API key is a
// failure of the service and is returned as it is; 401 and 403 (an invalid key) also say
// debrid.ErrNotAuthenticated. A rate limit (429) isn't "not available yet" either.
func swarmUnavailable(err error) error {
	if err == nil {
		return nil
	}
	if isAuthFailure(err) {
		return authFailure(err)
	}
	var af *apiFailure
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &af) {
		return fmt.Errorf("%w (%w)", err, debrid.ErrFileListUnavailable)
	}
	return err
}

// apiFailure is TorBox's failure answer to a request it took (HTTP 2xx, "success": false).
type apiFailure struct{ detail string }

func (e *apiFailure) Error() string { return "request failed: " + e.detail }

// isAuthFailure tells whether TorBox refused the API key (401 or 403).
func isAuthFailure(err error) bool {
	var se *statusError
	return errors.As(err, &se) && (se.code == http.StatusUnauthorized || se.code == http.StatusForbidden)
}

// authFailure is err marked as debrid.ErrNotAuthenticated (no-op if it already is).
func authFailure(err error) error {
	if errors.Is(err, debrid.ErrNotAuthenticated) {
		return err
	}
	return fmt.Errorf("%w (%w)", err, debrid.ErrNotAuthenticated)
}

// AddedTorrentFiles lists the files of the account's torrent id (debrid.AddedTorrentFileLister),
// with the same file IDs as GetTorrentInfo (the file's path in the torrent). The list is empty
// while TorBox is still fetching the torrent's metadata. A non-empty list is remembered for the
// torrent's hash, like a cached one.
func (t *TorBox) AddedTorrentFiles(id string) (*debrid.TorrentInfo, error) {
	status, err := t.AddedTorrentStatus(id)
	if err != nil {
		return nil, err
	}
	return status.Info, nil
}

// AddedTorrentStatus reads the account's torrent id once (debrid.AddedTorrentStatusReader): its
// files, as AddedTorrentFiles, and its download progress. TorBox has no file list while it
// downloads an uncached torrent (`files: null` until the download ends), but it tells the
// state, the done fraction and the seeders: the stream start gives up when they stop moving.
func (t *TorBox) AddedTorrentStatus(id string) (*debrid.AddedTorrentStatus, error) {
	tr, err := t.getTorrent(id)
	if err != nil {
		return nil, err
	}
	if tr == nil {
		return nil, fmt.Errorf("debrid: torrent %s not found", id)
	}
	files := make([]*TorrentInfoFile, 0, len(tr.Files))
	for _, f := range tr.Files {
		if f == nil || f.Name == "" {
			continue
		}
		files = append(files, &TorrentInfoFile{Name: strings.TrimPrefix(f.Name, "/"), Size: int64(f.Size)})
	}
	info := toDebridTorrentInfo(&TorrentInfo{Name: tr.Name, Hash: tr.Hash, Size: tr.Size, Files: files})
	if len(info.Files) > 0 && tr.Hash != "" {
		t.fileLists().put(tr.Hash, info)
	}
	done := min(max(tr.Progress, 0), 1)
	return &debrid.AddedTorrentStatus{
		Info:            info,
		State:           tr.DownloadState,
		Done:            done,
		DownloadedBytes: int64(done * float64(tr.Size)),
		Seeders:         tr.Seeds,
		Peers:           tr.Peers,
		DownloadSpeed:   int64(max(tr.DownloadSpeed, 0)),
	}, nil
}
