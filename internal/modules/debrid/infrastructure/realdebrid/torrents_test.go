package realdebrid

// Characterization tests (refactor step S-13): how the Real-Debrid adapter lists torrents and
// maps them today. A fake API on httptest; no real Real-Debrid, no real key.

import (
	"net/http"
	debrid "seanime/internal/modules/debrid/contracts"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetSettings(t *testing.T) {
	logger := zerolog.Nop()
	assert.Equal(t, debrid.Settings{ID: "realdebrid", Name: "RealDebrid"}, NewRealDebrid(&logger).GetSettings())
}

func TestAuthenticate_OnlyKeepsTheKey(t *testing.T) {
	logger := zerolog.Nop()
	p := NewRealDebridT(&logger)
	p.baseUrl = "http://192.0.2.1:1" // never called
	require.NoError(t, p.Authenticate("test-token"))
	key, ok := p.apiKey.Get()
	assert.True(t, ok)
	assert.Equal(t, "test-token", key)
}

func TestNotAuthenticated(t *testing.T) {
	logger := zerolog.Nop()
	_, err := NewRealDebrid(&logger).GetTorrents()
	assert.ErrorIs(t, err, debrid.ErrNotAuthenticated)
}

func TestGetTorrents_MapsAndSortsNewestFirst(t *testing.T) {
	var rawQuery string
	p, got := newTestProvider(t, http.StatusOK, `[
		{"id":"A1","filename":"Older","hash":"aaa","bytes":1024,"progress":37.9,"status":"downloading","added":"2026-01-02T03:04:05.000Z","speed":4096,"seeders":3},
		{"id":"B2","filename":"Newer","hash":"bbb","bytes":2048,"progress":100,"status":"downloaded","added":"2026-02-03T04:05:06.000Z"}
	]`)
	inner := p.client.Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	p.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rawQuery = r.URL.RawQuery
		return inner.RoundTrip(r)
	})

	items, err := p.GetTorrents()
	require.NoError(t, err)
	assert.Equal(t, "GET", got.method)
	assert.Equal(t, "/torrents", got.path)
	assert.Empty(t, rawQuery, "the \"active\" filter is built but never sent")
	assert.Equal(t, "Bearer test-token", got.auth)
	assert.Equal(t, "application/json", got.contentType)

	require.Len(t, items, 2)
	assert.Equal(t, &debrid.TorrentItem{
		ID: "B2", Name: "Newer", Hash: "bbb", Size: 2048, FormattedSize: "2.0 KiB", CompletionPercentage: 100,
		Status: debrid.TorrentItemStatusCompleted, AddedAt: "2026-02-03T04:05:06.000Z", Speed: "0 KiB/s", IsReady: true,
	}, items[0])
	assert.Equal(t, &debrid.TorrentItem{
		ID: "A1", Name: "Older", Hash: "aaa", Size: 1024, FormattedSize: "1.0 KiB", CompletionPercentage: 37,
		Status: debrid.TorrentItemStatusDownloading, AddedAt: "2026-01-02T03:04:05.000Z", Speed: "4.0 KiB/s", Seeders: 3,
	}, items[1])
}

func TestToDebridTorrentStatus(t *testing.T) {
	for status, want := range map[string]debrid.TorrentItemStatus{
		"downloading": debrid.TorrentItemStatusDownloading, "queued": debrid.TorrentItemStatusDownloading,
		"waiting_files_selection": debrid.TorrentItemStatusStalled, "magnet_conversion": debrid.TorrentItemStatusStalled,
		"downloaded": debrid.TorrentItemStatusCompleted, "dead": debrid.TorrentItemStatusCompleted,
		"uploading": debrid.TorrentItemStatusSeeding, "paused": debrid.TorrentItemStatusPaused,
	} {
		assert.Equal(t, want, toDebridTorrentStatus(&Torrent{Status: status}), status)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
