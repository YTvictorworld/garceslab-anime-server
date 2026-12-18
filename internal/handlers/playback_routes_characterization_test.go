package handlers

// Characterization test of the debrid stream routes (start, cancel) and the direct stream routes
// (refactor step S-15 (d)): the answers the TV and the web get, recorded before the viewer
// session logic moves into the playback module and the routes into its webapi. It covers the
// parked desktop player, a direct start per device, a full house, a relayed start, the cancel
// that frees the slot, and the direct stream routes without a stream. Regenerate the golden file
// only on purpose:
//
//	go test ./internal/handlers -run Characterization -update-golden

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"seanime/internal/database/db_bridge"
	"seanime/internal/releases/localfile"
	"testing"

	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

func TestCharacterizationPlaybackRoutes(t *testing.T) {
	env, _, provider := newViewersEnv(t)
	viewers := env.app.ViewerSessions()
	r := &charRecorder{env: env}
	var tokens []string
	for i, name := range []string{"Ana", "Bob", "Carl", "Dana"} {
		_, token := env.session(name, fmt.Sprintf("tv-%d", i))
		tokens = append(tokens, token)
	}
	start := func(client, token string, mediaID int, playbackType string) {
		hash := fmt.Sprintf("hash%d", mediaID)
		r.do(http.MethodPost, "/api/v1/debrid/stream/start", client, token, map[string]any{
			"mediaId": mediaID, "episodeNumber": 1, "aniDBEpisode": "1", "fileId": "1",
			"playbackType": playbackType, "clientId": client,
			"torrent": map[string]any{"name": "torrent-" + hash, "infoHash": hash, "magnetLink": "magnet:?xt=urn:btih:" + hash},
		})
		fmt.Fprintf(&r.out, "viewer sessions: %d\n\n", viewers.Count())
	}

	// The desktop player is parked: refused before anything else.
	start("tv-0", tokens[0], 1, "default")
	// Three devices play directly; a fourth finds the house full.
	for i := 0; i < 3; i++ {
		start(fmt.Sprintf("tv-%d", i), tokens[i], i+1, "externalPlayerLink")
	}
	start("tv-3", tokens[3], 4, "none")
	// The same device asks again (a retry): it keeps its slot.
	start("tv-0", tokens[0], 1, "externalPlayerLink")
	// A relayed start (the native player) needs the lane, which counts as a viewer: the house is
	// full.
	start("tv-3", tokens[3], 4, "nativeplayer")
	// A cancel frees the slot; the fourth device can start now.
	r.do(http.MethodPost, "/api/v1/debrid/stream/cancel", "tv-2", tokens[2], map[string]any{"options": map[string]any{"removeTorrent": false}})
	fmt.Fprintf(&r.out, "viewer sessions: %d\n\n", viewers.Count())
	start("tv-3", tokens[3], 4, "none")
	// A cancel without a session.
	r.do(http.MethodPost, "/api/v1/debrid/stream/cancel", "tv-9", "", map[string]any{})
	fmt.Fprintf(&r.out, "viewer sessions: %d\n\n", viewers.Count())
	// No body: not a direct start, so it takes the lane, and the start then fails, which frees the
	// lane again (#250: the golden file changed on purpose; the local file below no longer gets
	// PLAYBACK_BUSY and fails on the fake file instead).
	code, body := r.raw(http.MethodPost, "/api/v1/debrid/stream/start", "tv-9", "", nil)
	fmt.Fprintf(&r.out, "POST /api/v1/debrid/stream/start (no body, no profile) -> %s\n%s\n\n", http.StatusText(code), body)
	code, body = r.raw(http.MethodPost, "/api/v1/debrid/stream/start", "tv-1", tokens[1], nil)
	fmt.Fprintf(&r.out, "POST /api/v1/debrid/stream/start (no body) -> %s\n%s\n\n", http.StatusText(code), body)
	fmt.Fprintf(&r.out, "viewer sessions: %d\n\n", viewers.Count())
	for _, id := range []string{"hash1", "hash2", "hash4"} {
		close(provider.gate("item-" + id))
	}

	// The direct stream routes, without a stream. The local files come from the process-wide
	// cache that earlier tests of the package fill (the golden file was recorded that way): set it
	// here, so the answer doesn't depend on which tests ran before (with -count or -run, the play
	// route answered "record not found" from the empty database instead).
	files, filesID := db_bridge.LocalFilesCache()
	db_bridge.SetLocalFilesCache(mo.Some([]*localfile.LocalFile{}), 0)
	t.Cleanup(func() { db_bridge.SetLocalFilesCache(files, filesID) })
	video := filepath.Join(t.TempDir(), "episode.mkv")
	require.NoError(t, os.WriteFile(video, []byte("not really a video"), 0o644))
	r.replace = map[string]string{video: "<video>"}
	r.do(http.MethodPost, "/api/v1/directstream/play/localfile", "tv-0", tokens[0], map[string]any{"path": video, "clientId": "tv-0"})
	r.do(http.MethodPost, "/api/v1/directstream/subs/convert-subs", "tv-0", tokens[0], map[string]any{})
	r.do(http.MethodPost, "/api/v1/directstream/subs/convert-subs", "tv-0", tokens[0], map[string]any{"content": "1\n00:00:01,000 --> 00:00:02,000\nHi\n"})
	r.do(http.MethodPost, "/api/v1/directstream/subs/convert-subs", "tv-0", tokens[0], map[string]any{"url": "http://127.0.0.1/x.srt", "to": "vtt"})
	for _, p := range []string{"/api/v1/directstream/stream?id=1", "/api/v1/directstream/att/font.ttf"} {
		code, body := r.raw(http.MethodGet, p, "tv-0", tokens[0], nil)
		fmt.Fprintf(&r.out, "GET %s -> %s\n%s\n\n", p, http.StatusText(code), body)
	}

	r.check(t, "playback_routes_characterization.golden")
}

// TestBenchmarkDebridStreamStartRoute measures a direct stream start through the route (the
// viewer session, then the debrid start, which answers before the link is ready), as the TV calls
// it. The test environment needs a *testing.T, so it is a test that runs a benchmark, only with
// PLAYBACK_ROUTE_BENCH=1 (refactor step S-15 (d) compares it before and after the move):
//
//	PLAYBACK_ROUTE_BENCH=1 go test ./internal/handlers -run TestBenchmarkDebridStreamStartRoute -v
func TestBenchmarkDebridStreamStartRoute(t *testing.T) {
	if os.Getenv("PLAYBACK_ROUTE_BENCH") != "1" {
		t.Skip("set PLAYBACK_ROUTE_BENCH=1 to run the benchmark")
	}
	env, _, provider := newViewersEnv(t)
	_, token := env.session("Ana", "tv-0")
	i := 0
	res := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			i++
			hash := fmt.Sprintf("bench%d", i)
			close(provider.gate("item-" + hash))
			code, _ := env.call(http.MethodPost, "/api/v1/debrid/stream/start", "tv-0", token, map[string]any{
				"mediaId": 1, "episodeNumber": 1, "aniDBEpisode": "1", "fileId": "1",
				"playbackType": "externalPlayerLink", "clientId": "tv-0",
				"torrent": map[string]any{"name": "torrent-" + hash, "infoHash": hash, "magnetLink": "magnet:?xt=urn:btih:" + hash},
			})
			if code != http.StatusOK {
				b.Fatalf("start answered %d", code)
			}
		}
	})
	t.Logf("BenchmarkDebridStreamStartRoute %s %s", res.String(), res.MemString())
}
