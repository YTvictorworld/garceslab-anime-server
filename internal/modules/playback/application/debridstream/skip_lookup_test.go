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

// reorderedProvider is an uncached release whose file list the previews already read (the
// lookup answers, as TorBox's remembered swarm lookup does), while the account lists the same
// files in another order.
type reorderedProvider struct {
	pendingProvider
	preview []*debrid.TorrentItemFile
}

func (p *reorderedProvider) GetTorrentInfo(opts debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error) {
	p.pmu.Lock()
	p.lookups++
	p.pmu.Unlock()
	return &debrid.TorrentInfo{Hash: opts.InfoHash, Files: p.preview}, nil
}

// Review of #289: the file picked by hand is a position in the list the user was shown (the
// previews). Skipping the lookup applied it to the account's list instead, which can come in
// another order, and the wrong episode played. A pick with a chosen file keeps the lookup and
// streams the file the user chose.
func TestManualSelection_UncachedPackWithChosenFileKeepsTheLookup(t *testing.T) {
	fastPendingFiles(t, 5*time.Second)
	e08, e09 := torboxFile("Show S01/Show - 08.mkv", 0), torboxFile("Show S01/Show - 09.mkv", 1)
	provider := &reorderedProvider{
		pendingProvider: pendingProvider{
			waitProvider: waitProvider{ready: map[string]bool{"pack": true}},
			files: map[string][]*debrid.TorrentItemFile{"pack": { // the account: 09 first
				torboxFile("Show S01/Show - 09.mkv", 0),
				torboxFile("Show S01/Show - 08.mkv", 1),
			}},
		},
		preview: []*debrid.TorrentItemFile{e08, e09}, // what the user saw: 08, 09
	}
	repo, ws, _ := newSessionTestRepo(t, provider)

	idx := 1 // "Show - 09" in the previews
	require.NoError(t, repo.StartStream(context.Background(), manualStart("pack", "Show S01", &idx)))

	linkPayload(t, ws)
	assert.Equal(t, "Show S01/Show - 09.mkv", provider.streamedFile("item-pack"), "the file the user chose")
	assert.Equal(t, 1, provider.lookupCount())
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
