package extension_repo

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"seanime/internal/events"
	goja_runtime "seanime/internal/modules/extensions/application/gojaruntime"
	"seanime/internal/modules/extensions/application/plugin"
	extension "seanime/internal/modules/extensions/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/util"
	"testing"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

const asyncAnimeTorrentProviderPayload = `
class Provider {
  async search() {
    await Promise.resolve("ready")

    return [{
      name: "[SubsPlease] Frieren - 01 (1080p)",
      date: "2024-01-01T00:00:00Z",
      size: 1,
      seeders: 10,
      leechers: 1,
      downloadCount: 20,
      link: "https://example.com/search",
      downloadUrl: "",
      infoHash: "async-search-hash",
      resolution: "1080p",
      episodeNumber: 1
    }]
  }

  async smartSearch() {
    await Promise.resolve("ready")
    return []
  }

  async getTorrentInfoHash(torrent) {
    return torrent.infoHash || ""
  }

  async getTorrentMagnetLink() {
    await Promise.resolve("ready")
    return "magnet:?xt=urn:btih:async-search-hash"
  }

  async getLatest() {
    await Promise.resolve("ready")

    return [{
      name: "[SubsPlease] Frieren - 02 (1080p)",
      date: "2026-01-02T00:00:00Z",
      size: 2,
      seeders: 11,
      leechers: 1,
      downloadCount: 22,
      link: "https://example.com/latest",
      downloadUrl: "",
      infoHash: "async-latest-hash",
      resolution: "1080p",
      episodeNumber: 2
    }]
  }

  getSettings() {
    return {
      canSmartSearch: true,
      smartSearchFilters: [],
      supportsAdult: false,
      type: "main"
    }
  }
}
`

func newTestGojaAnimeTorrentProvider(t testing.TB) *GojaAnimeTorrentProvider {
	t.Helper()

	logger := util.NewLogger()
	runtimeManager := goja_runtime.NewManager(logger)
	wsEventManager := events.NewMockWSEventManager(logger)
	ext := &extension.Extension{
		ID:       "test-async-provider",
		Name:     "test async provider",
		Version:  "0.1.0",
		Language: extension.LanguageJavascript,
		Type:     extension.TypeAnimeTorrentProvider,
		Payload:  asyncAnimeTorrentProviderPayload,
	}

	_, provider, err := NewGojaAnimeTorrentProvider(ext, ext.Language, logger, runtimeManager, wsEventManager, plugin.NewAppContext())
	require.NoError(t, err)

	return provider
}

func TestGojaAnimeTorrentProviderCallClassMethod(t *testing.T) {
	provider := newTestGojaAnimeTorrentProvider(t)

	raw, err := provider.callClassMethod(context.Background(), "search", structToMap(hibiketorrent.AnimeSearchOptions{Query: "Frieren"}))
	require.NoError(t, err)

	_, isGojaValue := raw.(goja.Value)
	require.False(t, isGojaValue)

	_, isPromise := raw.(*goja.Promise)
	require.False(t, isPromise)

	items, ok := raw.([]interface{})
	require.True(t, ok)
	require.Len(t, items, 1)

	item, ok := items[0].(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, "async-search-hash", item["infoHash"])
}

func TestGojaAnimeTorrentProviderAsyncMethods(t *testing.T) {
	provider := newTestGojaAnimeTorrentProvider(t)

	for i := range 20 {
		results, err := provider.Search(hibiketorrent.AnimeSearchOptions{Query: "Frieren"})
		require.NoErrorf(t, err, "iteration %d", i)
		require.Len(t, results, 1)
		require.Equal(t, "test-async-provider", results[0].Provider)
		require.Equal(t, "async-search-hash", results[0].InfoHash)
	}

	latest, err := provider.GetLatest()
	require.NoError(t, err)
	require.Len(t, latest, 1)
	require.Equal(t, "async-latest-hash", latest[0].InfoHash)

	infoHash, err := provider.GetTorrentInfoHash(&hibiketorrent.AnimeTorrent{InfoHash: "async-search-hash"})
	require.NoError(t, err)
	require.Equal(t, "async-search-hash", infoHash)

}

// Garceslab Anime: the provider's promise is settled by BindFetch's request goroutine, another
// goroutine; callClassMethod must not read or export it while that goroutine is using the runtime.
func TestGojaAnimeTorrentProviderCallClassMethodWithFetch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"infoHash":"fetched-hash","name":"[SubsPlease] Frieren - 03 (1080p)"}`))
	}))
	defer server.Close()

	logger := util.NewLogger()
	ext := &extension.Extension{
		ID:       "test-fetch-provider",
		Name:     "test fetch provider",
		Version:  "0.1.0",
		Language: extension.LanguageJavascript,
		Type:     extension.TypeAnimeTorrentProvider,
		Payload: fmt.Sprintf(`
class Provider {
  async search() {
    const res = await fetch(%q)
    const data = await res.json()
    return [{ name: data.name, infoHash: data.infoHash, link: res.url, seeders: res.status }]
  }
  async smartSearch() { return [] }
  async getTorrentInfoHash(torrent) { return torrent.infoHash || "" }
  async getTorrentMagnetLink() { return "" }
  async getLatest() { return [] }
  getSettings() { return { canSmartSearch: false, smartSearchFilters: [], supportsAdult: false, type: "main" } }
}
`, server.URL),
	}

	_, provider, err := NewGojaAnimeTorrentProvider(ext, ext.Language, logger, goja_runtime.NewManager(logger), events.NewMockWSEventManager(logger), plugin.NewAppContext())
	require.NoError(t, err)

	for i := range 10 {
		raw, err := provider.callClassMethod(context.Background(), "search", structToMap(hibiketorrent.AnimeSearchOptions{Query: "Frieren"}))
		require.NoErrorf(t, err, "iteration %d", i)

		items, ok := raw.([]interface{})
		require.True(t, ok)
		require.Len(t, items, 1)
		item, ok := items[0].(map[string]interface{})
		require.True(t, ok)
		require.Equal(t, "fetched-hash", item["infoHash"])
		require.EqualValues(t, http.StatusOK, item["seeders"])
	}
}
