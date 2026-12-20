package handlers

// #209: a hand-made request without "media" (the TV and the web always send it) made the debrid
// "add torrent" route dereference a nil pointer; Echo recovered the panic into a 500. The two
// file-preview routes had the same pattern. They now answer 400 with a plain message.

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoutesWithoutMediaAnswer400(t *testing.T) {
	env, _, _ := newViewersEnv(t)
	_, token := env.session("Ana", "tv-ana")
	torrent := map[string]any{"name": "Show - 01", "infoHash": "abc", "magnetLink": "magnet:?xt=urn:btih:abc"}

	calls := []struct {
		name, path string
		body       map[string]any
	}{
		{"debrid add torrent", "/api/v1/debrid/torrents", map[string]any{"torrents": []any{torrent}, "destination": t.TempDir()}},
		{"debrid file previews", "/api/v1/debrid/torrents/file-previews", map[string]any{"torrent": torrent, "episodeNumber": 1}},
		{"torrent stream file previews", "/api/v1/torrentstream/torrent-file-previews", map[string]any{"torrent": torrent, "episodeNumber": 1}},
	}
	for _, c := range calls {
		t.Run(c.name, func(t *testing.T) {
			var code int
			var body string
			require.NotPanics(t, func() {
				code, body = env.rawCall(http.MethodPost, c.path, "tv-ana", token, c.body)
			})
			assert.Equal(t, http.StatusBadRequest, code, body)
			assert.Contains(t, body, "media is required: the request doesn't say which anime it is for")
		})
	}
}
