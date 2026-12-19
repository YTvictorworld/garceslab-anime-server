package debridstream

// A release picked by hand that the debrid service has no cache for is added without the
// metadata lookup first (finder.go, plan §4.6 bis): the service just said it isn't cached, so
// its file list could only come from the BitTorrent network (TorBox: about 10 s, and it almost
// never finishes for a fresh release). Fake provider, no debrid service.

import (
	"context"
	debrid "seanime/internal/modules/debrid/contracts"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cachedPendingProvider is pendingProvider whose instant availability lists the hashes of
// cached: their file list is known before adding them.
type cachedPendingProvider struct {
	pendingProvider
	cached map[string]*debrid.TorrentInfo
}

func (p *cachedPendingProvider) GetInstantAvailability(hashes []string) map[string]debrid.TorrentItemInstantAvailability {
	out := map[string]debrid.TorrentItemInstantAvailability{}
	for _, h := range hashes {
		if _, ok := p.cached[h]; ok {
			out[h] = debrid.TorrentItemInstantAvailability{}
		}
	}
	return out
}

func (p *cachedPendingProvider) GetTorrentInfo(opts debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error) {
	if info, ok := p.cached[opts.InfoHash]; ok {
		p.pmu.Lock()
		p.lookups++
		p.pmu.Unlock()
		return info, nil
	}
	return p.pendingProvider.GetTorrentInfo(opts)
}

// Before: the start asked the service for the file list of a release it had just said wasn't
// cached (TorBox read it from the swarm for ~10 s, then failed), and only then added it. Now it
// goes straight to adding it; the file is chosen from the account's list, the same file.
func TestManualSelection_UncachedSkipsTheMetadataLookup(t *testing.T) {
	fastPendingFiles(t, 5*time.Second)
	provider := &pendingProvider{
		waitProvider: waitProvider{ready: map[string]bool{"nia": true}},
		files:        map[string][]*debrid.TorrentItemFile{"nia": {torboxFile(niaMeGusta+"/"+niaMeGusta+".mkv", 0)}},
		after:        2,
	}
	repo, ws, _ := newSessionTestRepo(t, provider)

	require.NoError(t, repo.StartStream(context.Background(), manualStart("nia", niaMeGusta, nil)))

	link := linkPayload(t, ws)
	assert.Equal(t, "https://cdn.invalid/item-nia/episode.mkv", link.Url)
	assert.Zero(t, provider.lookupCount(), "no metadata lookup for a release the service has no cache for")
	assert.Equal(t, []string{"nia"}, provider.addedHashes())
	assert.Equal(t, niaMeGusta+"/"+niaMeGusta+".mkv", provider.streamedFile("item-nia"), "the episode's file is still chosen")
}

// The file picked by hand in an uncached pack is still the one streamed without the lookup.
func TestManualSelection_UncachedPackSkipsTheLookupAndKeepsTheChosenFile(t *testing.T) {
	fastPendingFiles(t, 5*time.Second)
	provider := &pendingProvider{
		waitProvider: waitProvider{ready: map[string]bool{"pack": true}},
		files: map[string][]*debrid.TorrentItemFile{"pack": {
			torboxFile("Show S01/Show - 08.mkv", 0),
			torboxFile("Show S01/Show - 09.mkv", 1),
		}},
		after: 1,
	}
	repo, ws, _ := newSessionTestRepo(t, provider)

	idx := 1
	require.NoError(t, repo.StartStream(context.Background(), manualStart("pack", "Show S01", &idx)))

	linkPayload(t, ws)
	assert.Zero(t, provider.lookupCount())
	assert.Equal(t, "Show S01/Show - 09.mkv", provider.streamedFile("item-pack"))
}

// A cached release keeps the lookup (its list comes from the service's cache at once) and its
// file is chosen before adding it, as before.
func TestManualSelection_CachedKeepsTheLookup(t *testing.T) {
	fastPendingFiles(t, 5*time.Second)
	provider := &cachedPendingProvider{
		pendingProvider: pendingProvider{waitProvider: waitProvider{ready: map[string]bool{"ok": true}}},
		cached: map[string]*debrid.TorrentInfo{"ok": {Hash: "ok", Files: []*debrid.TorrentItemFile{
			torboxFile("Show S01/Show - 08.mkv", 0),
			torboxFile("Show S01/Show - 09.mkv", 1),
		}}},
	}
	repo, ws, _ := newSessionTestRepo(t, provider)

	idx := 1
	require.NoError(t, repo.StartStream(context.Background(), manualStart("ok", "Show S01", &idx)))

	linkPayload(t, ws)
	assert.Equal(t, 1, provider.lookupCount())
	assert.Equal(t, "Show S01/Show - 09.mkv", provider.streamedFile("item-ok"))
	for _, m := range streamMessages(ws) {
		assert.NotContains(t, m, "files…", "no wait for the account's file list")
	}
}
