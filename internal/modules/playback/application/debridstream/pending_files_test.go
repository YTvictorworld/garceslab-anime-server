package debridstream

// Tests for releases TorBox has no cache for and whose file list it can't read before they are
// added (pending_files.go). Fake provider, no debrid service.

import (
	"context"
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pendingProvider is TorBox-like: the file list of a hash in files can't be read before the
// torrent is added (GetTorrentInfo fails as TorBox's swarm lookup does); once added, the
// account lists its files after `after` reads (the metadata being fetched).
type pendingProvider struct {
	waitProvider
	files map[string][]*debrid.TorrentItemFile
	after int

	pmu      sync.Mutex
	reads    map[string]int
	streamed map[string]string // torrent item id -> file id asked for
	lookups  int               // GetTorrentInfo calls (TorBox: the ~10 s swarm lookup)
}

func (p *pendingProvider) GetTorrentInfo(opts debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error) {
	p.pmu.Lock()
	p.lookups++
	p.pmu.Unlock()
	if _, ok := p.files[opts.InfoHash]; ok {
		return nil, fmt.Errorf("torbox: torrent info timed out after 10s: context deadline exceeded (%w)", debrid.ErrFileListUnavailable)
	}
	return nil, fmt.Errorf("unexpected hash %s", opts.InfoHash)
}

func (p *pendingProvider) AddedTorrentFiles(id string) (*debrid.TorrentInfo, error) {
	hash := strings.TrimPrefix(id, "item-")
	p.pmu.Lock()
	if p.reads == nil {
		p.reads = map[string]int{}
	}
	p.reads[hash]++
	n := p.reads[hash]
	p.pmu.Unlock()
	files, ok := p.files[hash]
	if !ok {
		return nil, fmt.Errorf("torrent %s not in the account", id)
	}
	if n <= p.after {
		return &debrid.TorrentInfo{Hash: hash}, nil // still fetching the metadata
	}
	return &debrid.TorrentInfo{Hash: hash, Files: files}, nil
}

func (p *pendingProvider) GetTorrentStreamUrl(ctx context.Context, opts debrid.StreamTorrentOptions, itemCh chan debrid.TorrentItem) (string, error) {
	p.pmu.Lock()
	if p.streamed == nil {
		p.streamed = map[string]string{}
	}
	p.streamed[opts.ID] = opts.FileId
	p.pmu.Unlock()
	return p.waitProvider.GetTorrentStreamUrl(ctx, opts, itemCh)
}

func (p *pendingProvider) lookupCount() int {
	p.pmu.Lock()
	defer p.pmu.Unlock()
	return p.lookups
}

func (p *pendingProvider) streamedFile(id string) string {
	p.pmu.Lock()
	defer p.pmu.Unlock()
	return p.streamed[id]
}

func torboxFile(path string, idx int) *debrid.TorrentItemFile {
	name := path[strings.LastIndex(path, "/")+1:]
	return &debrid.TorrentItemFile{ID: path, Index: idx, Name: name, Path: "/" + path, Size: 100}
}

func fastPendingFiles(t *testing.T, limit time.Duration) {
	setTestTune(t, func(tu *tunables) { tu.pendingFilesPoll, tu.pendingFilesLimit = 10*time.Millisecond, limit })
}

const niaMeGusta = "Nia Liston The Merciless Maiden S01E09 1080p AV1 10bit-MeGusta"

func manualStart(hash, name string, fileIndex *int) *StartStreamOptions {
	return &StartStreamOptions{
		MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", ClientId: "tv-a",
		PlaybackType: PlaybackTypeExternalPlayer,
		Torrent:      &hibiketorrent.AnimeTorrent{Name: name, InfoHash: hash, MagnetLink: "magnet:?xt=urn:btih:" + hash, Link: "https://addon.invalid/s/<signed>/playback/" + hash},
		FileIndex:    fileIndex,
	}
}

func waitForMessage(t *testing.T, ws *recordingWS, part string) {
	t.Helper()
	waitFor(t, fmt.Sprintf("a status with %q", part), func() bool {
		for _, m := range streamMessages(ws) {
			if strings.Contains(m, part) {
				return true
			}
		}
		return false
	})
}

// Regression (2026-12-02, Nia Liston episode 9 picked by hand, not cached on TorBox): the
// stream start failed after 10 s with "torrent info timed out" and nothing was added. Now the
// release is added, its file list is read from the account once TorBox has the metadata, and
// that file is streamed.
func TestManualSelection_UncachedWithoutFileListIsAddedThenStreamed(t *testing.T) {
	fastPendingFiles(t, 5*time.Second)
	provider := &pendingProvider{
		waitProvider: waitProvider{ready: map[string]bool{"nia": true}},
		files:        map[string][]*debrid.TorrentItemFile{"nia": {torboxFile(niaMeGusta+"/"+niaMeGusta+".mkv", 0)}},
		after:        3,
	}
	repo, ws, _ := newSessionTestRepo(t, provider)

	require.NoError(t, repo.StartStream(context.Background(), manualStart("nia", niaMeGusta, nil)))

	link := linkPayload(t, ws)
	assert.Equal(t, "https://cdn.invalid/item-nia/episode.mkv", link.Url)
	assert.Equal(t, []string{"nia"}, provider.addedHashes(), "added once")
	assert.Equal(t, niaMeGusta+"/"+niaMeGusta+".mkv", provider.streamedFile("item-nia"))
	assert.Contains(t, streamMessages(ws), "Waiting for TorBox to find the release's files…")
	for _, m := range streamMessages(ws) {
		assert.NotContains(t, m, "Failed")
	}
}

// A file picked by hand in a pack is the one streamed once the list is known.
func TestManualSelection_UncachedPackUsesChosenFile(t *testing.T) {
	fastPendingFiles(t, 5*time.Second)
	provider := &pendingProvider{
		waitProvider: waitProvider{ready: map[string]bool{"pack": true}},
		files: map[string][]*debrid.TorrentItemFile{"pack": {
			torboxFile("Show S01/Show - 08.mkv", 0),
			torboxFile("Show S01/Show - 09.mkv", 1),
			torboxFile("Show S01/Show - 10.mkv", 2),
		}},
		after: 1,
	}
	repo, ws, _ := newSessionTestRepo(t, provider)

	idx := 1
	require.NoError(t, repo.StartStream(context.Background(), manualStart("pack", "Show S01", &idx)))

	linkPayload(t, ws)
	assert.Equal(t, "Show S01/Show - 09.mkv", provider.streamedFile("item-pack"))
}

// When TorBox never finds the release's files, the start fails with a clear reason after the
// limit instead of waiting forever.
func TestManualSelection_UncachedFilesNeverFoundFails(t *testing.T) {
	fastPendingFiles(t, 150*time.Millisecond)
	provider := &pendingProvider{
		waitProvider: waitProvider{ready: map[string]bool{"nia": true}},
		files:        map[string][]*debrid.TorrentItemFile{"nia": {torboxFile("x.mkv", 0)}},
		after:        1 << 30,
	}
	repo, ws, _ := newSessionTestRepo(t, provider)

	require.NoError(t, repo.StartStream(context.Background(), manualStart("nia", niaMeGusta, nil)))

	waitForMessage(t, ws, "Failed to get stream URL, the release's files were not found within 150ms")
	assert.Equal(t, []string{"nia"}, provider.addedHashes())
	assert.Empty(t, provider.streamedFile("item-nia"), "no stream link asked without a file")
}

// A service that can't list an added torrent's files keeps the old behaviour: the error.
func TestManualSelection_FileListErrorWithoutListerFails(t *testing.T) {
	provider := &waitProvider{ready: map[string]bool{"nia": true}}
	repo, _, _ := newSessionTestRepo(t, &noListerProvider{provider})

	err := repo.StartStream(context.Background(), manualStart("nia", niaMeGusta, nil))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Failed to analyze torrent")
	assert.Empty(t, provider.addedHashes())
}

type noListerProvider struct{ *waitProvider }

func (p *noListerProvider) GetTorrentInfo(debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error) {
	return nil, fmt.Errorf("timed out (%w)", debrid.ErrFileListUnavailable)
}

// "Wait for the release with my language" with a release whose file list is pending: fetching
// the metadata doesn't count as a stalled download, the file is chosen once known and the
// Spanish release plays, not the fallback.
func TestLanguageWait_PendingFileListPlaysWaitedRelease(t *testing.T) {
	fastPendingFiles(t, 5*time.Second)
	setStall(t, 100*time.Millisecond)
	provider := &pendingProvider{
		waitProvider: waitProvider{ready: map[string]bool{"kotopi": true, "varyg": true}},
		files:        map[string][]*debrid.TorrentItemFile{"kotopi": {torboxFile("kotopi.mkv", 0)}},
		after:        30, // ~300 ms of metadata fetching, longer than the stall limit
	}
	repo, ws, _ := newSessionTestRepo(t, provider)
	repo.streamManager.findBest = func(ctx context.Context, _ debrid.Provider, _ *anilist.CompleteAnime, _ int, _ func(string)) (*playbackTorrent, error) {
		return &playbackTorrent{
			torrent:      &hibiketorrent.AnimeTorrent{Name: waitSpanish, InfoHash: "kotopi", MagnetLink: "magnet:?xt=urn:btih:kotopi"},
			pendingFiles: true,
			fallback: &playbackTorrent{
				torrent: &hibiketorrent.AnimeTorrent{Name: waitEnglish, InfoHash: "varyg", MagnetLink: "magnet:?xt=urn:btih:varyg"},
				fileId:  "varyg.mkv",
			},
			waitLanguage: "Spanish",
		}, nil
	}
	require.NoError(t, repo.StartStream(context.Background(), &StartStreamOptions{
		MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", ClientId: "tv-a",
		PlaybackType: PlaybackTypeExternalPlayer, AutoSelect: true,
	}))

	link := linkPayload(t, ws)
	assert.Equal(t, "https://cdn.invalid/item-kotopi/episode.mkv", link.Url)
	assert.Equal(t, []string{"kotopi"}, provider.addedHashes(), "no fallback")
	assert.Equal(t, "kotopi.mkv", provider.streamedFile("item-kotopi"))
}

// With a pending file list, the language wait's time limit still applies: the fallback plays.
func TestLanguageWait_PendingFileListLimitFallsBack(t *testing.T) {
	fastPendingFiles(t, 5*time.Second)
	t.Setenv(LanguageWaitEnvVar, "300ms")
	provider := &pendingProvider{
		waitProvider: waitProvider{ready: map[string]bool{"varyg": true}},
		files:        map[string][]*debrid.TorrentItemFile{"kotopi": {torboxFile("kotopi.mkv", 0)}},
		after:        1 << 30,
	}
	repo, ws, _ := newSessionTestRepo(t, provider)
	repo.streamManager.findBest = func(ctx context.Context, _ debrid.Provider, _ *anilist.CompleteAnime, _ int, _ func(string)) (*playbackTorrent, error) {
		return &playbackTorrent{
			torrent:      &hibiketorrent.AnimeTorrent{Name: waitSpanish, InfoHash: "kotopi", MagnetLink: "magnet:?xt=urn:btih:kotopi"},
			pendingFiles: true,
			fallback: &playbackTorrent{
				torrent: &hibiketorrent.AnimeTorrent{Name: waitEnglish, InfoHash: "varyg", MagnetLink: "magnet:?xt=urn:btih:varyg"},
				fileId:  "varyg.mkv",
			},
			waitLanguage: "Spanish",
		}, nil
	}
	require.NoError(t, repo.StartStream(context.Background(), &StartStreamOptions{
		MediaId: 1, EpisodeNumber: 9, AniDBEpisode: "9", ClientId: "tv-a",
		PlaybackType: PlaybackTypeExternalPlayer, AutoSelect: true,
	}))

	link := linkPayload(t, ws)
	assert.Equal(t, "https://cdn.invalid/item-varyg/episode.mkv", link.Url)
	assert.Equal(t, []string{"kotopi", "varyg"}, provider.addedHashes())
	assert.Equal(t, "varyg.mkv", provider.streamedFile("item-varyg"))
}
