package host

import (
	"net/http"
	"testing"

	"seanime/internal/events"
	"seanime/internal/modules/profiles/contracts/sessions"

	"github.com/stretchr/testify/require"
)

// #376 review (TV simulator): the TV played episode 1 directly (manual tracking), then started
// the same episode again (handing the release to the server) and ended its previous tracking a
// moment later. That late cancel ended the new start's viewer session, which cancelled the start
// with no word to the TV. A cancel only ends a session that is tracking now; the new start goes on.
func TestALateTrackingCancelDoesNotStopANewerStart(t *testing.T) {
	env, ws, provider := newViewersEnv(t)
	viewers := env.app.ViewerSessions()
	_, tok := env.session("Ana", "tv-ana")

	startDirectAndWait(t, env, ws, provider, "tv-ana", tok, 1)
	code, _ := env.call(http.MethodPost, "/api/v1/playback-manager/manual-tracking/start", "tv-ana", tok,
		map[string]any{"mediaId": 1, "episodeNumber": 1, "clientId": "tv-ana"})
	require.Equal(t, http.StatusOK, code)
	old, ok := viewers.Get("tv-ana")
	require.True(t, ok)
	require.Equal(t, sessions.StatePlaying, old.State)

	// The same episode starts again (another release), its link still on its way.
	hash := "hash1b"
	code, res := env.call(http.MethodPost, "/api/v1/debrid/stream/start", "tv-ana", tok, map[string]any{
		"mediaId": 1, "episodeNumber": 1, "aniDBEpisode": "1", "fileId": "1",
		"playbackType": "externalPlayerLink", "clientId": "tv-ana",
		"torrent": map[string]any{"name": "torrent-" + hash, "infoHash": hash, "magnetLink": "magnet:?xt=urn:btih:" + hash},
	})
	require.Equal(t, http.StatusOK, code, res)
	cur, ok := viewers.Get("tv-ana")
	require.True(t, ok)
	require.NotEqual(t, old.ID, cur.ID, "the new start took a new session")

	// The previous playback's tracking is cancelled late, for the same episode.
	code, _ = env.call(http.MethodPost, "/api/v1/playback-manager/manual-tracking/cancel", "tv-ana", tok,
		map[string]any{"mediaId": 1, "episodeNumber": 1})
	require.Equal(t, http.StatusOK, code)
	after, ok := viewers.Get("tv-ana")
	require.True(t, ok, "the new start's session goes on")
	require.Equal(t, cur.ID, after.ID)

	// Its link arrives: the start was not cancelled.
	close(provider.gate("item-" + hash))
	waitUntil(t, "the new start's link", func() bool {
		return ws.has("tv-ana", events.ExternalPlayerOpenURL, "item-"+hash)
	})

	// Once the new playback is tracked, a cancel ends it as before.
	code, _ = env.call(http.MethodPost, "/api/v1/playback-manager/manual-tracking/start", "tv-ana", tok,
		map[string]any{"mediaId": 1, "episodeNumber": 1, "clientId": "tv-ana"})
	require.Equal(t, http.StatusOK, code)
	code, _ = env.call(http.MethodPost, "/api/v1/playback-manager/manual-tracking/cancel", "tv-ana", tok,
		map[string]any{"mediaId": 1, "episodeNumber": 1})
	require.Equal(t, http.StatusOK, code)
	_, ok = viewers.Get("tv-ana")
	require.False(t, ok, "a tracked playback's cancel frees the slot")
}

// Leaving the player while the next episode loads (after tracking the previous one) still frees
// the slot: the cancel names the loading episode, not the tracked one.
func TestLeavingWhileTheNextEpisodeLoadsStillFreesTheSlot(t *testing.T) {
	env, ws, provider := newViewersEnv(t)
	viewers := env.app.ViewerSessions()
	_, tok := env.session("Ana", "tv-ana")

	startDirectAndWait(t, env, ws, provider, "tv-ana", tok, 1)
	code, _ := env.call(http.MethodPost, "/api/v1/playback-manager/manual-tracking/start", "tv-ana", tok,
		map[string]any{"mediaId": 1, "episodeNumber": 1, "clientId": "tv-ana"})
	require.Equal(t, http.StatusOK, code)

	code, res := startDirect(env, "tv-ana", tok, 2) // another show, its link on its way
	require.Equal(t, http.StatusOK, code, res)
	code, _ = env.call(http.MethodPost, "/api/v1/playback-manager/manual-tracking/cancel", "tv-ana", tok,
		map[string]any{"mediaId": 2, "episodeNumber": 1})
	require.Equal(t, http.StatusOK, code)
	_, ok := viewers.Get("tv-ana")
	require.False(t, ok, "the loading start's slot is freed")
}

// #376 review: the tracked session ended without a cancel (idle here; also a TV switched off,
// disconnected, or stopped from Settings). The device starts the same episode again later and
// leaves while it loads: that cancel isn't a late one (the new session replaced nothing) and
// frees the slot.
func TestAfterTheTrackedSessionEndedLeavingWhileLoadingFreesTheSlot(t *testing.T) {
	env, ws, provider := newViewersEnv(t)
	viewers := env.app.ViewerSessions()
	_, tok := env.session("Ana", "tv-ana")

	startDirectAndWait(t, env, ws, provider, "tv-ana", tok, 1)
	code, _ := env.call(http.MethodPost, "/api/v1/playback-manager/manual-tracking/start", "tv-ana", tok,
		map[string]any{"mediaId": 1, "episodeNumber": 1, "clientId": "tv-ana"})
	require.Equal(t, http.StatusOK, code)
	require.True(t, viewers.Release("tv-ana", 0, 0, sessions.ReasonIdle))

	hash := "hash1c"
	code, res := env.call(http.MethodPost, "/api/v1/debrid/stream/start", "tv-ana", tok, map[string]any{
		"mediaId": 1, "episodeNumber": 1, "aniDBEpisode": "1", "fileId": "1",
		"playbackType": "externalPlayerLink", "clientId": "tv-ana",
		"torrent": map[string]any{"name": "torrent-" + hash, "infoHash": hash, "magnetLink": "magnet:?xt=urn:btih:" + hash},
	})
	require.Equal(t, http.StatusOK, code, res)
	code, _ = env.call(http.MethodPost, "/api/v1/playback-manager/manual-tracking/cancel", "tv-ana", tok,
		map[string]any{"mediaId": 1, "episodeNumber": 1})
	require.Equal(t, http.StatusOK, code)
	_, ok := viewers.Get("tv-ana")
	require.False(t, ok, "the loading start's slot is freed")
}

// #376 review: the start was restarted twice before the late cancel of the tracked playback
// arrived (A tracked → B → C). The cancel still belongs to A and leaves C alone.
func TestALateTrackingCancelAfterTwoRestartsDoesNotStopTheNewest(t *testing.T) {
	env, ws, provider := newViewersEnv(t)
	viewers := env.app.ViewerSessions()
	_, tok := env.session("Ana", "tv-ana")

	startDirectAndWait(t, env, ws, provider, "tv-ana", tok, 1)
	code, _ := env.call(http.MethodPost, "/api/v1/playback-manager/manual-tracking/start", "tv-ana", tok,
		map[string]any{"mediaId": 1, "episodeNumber": 1, "clientId": "tv-ana"})
	require.Equal(t, http.StatusOK, code)

	start := func(hash string) {
		code, res := env.call(http.MethodPost, "/api/v1/debrid/stream/start", "tv-ana", tok, map[string]any{
			"mediaId": 1, "episodeNumber": 1, "aniDBEpisode": "1", "fileId": "1",
			"playbackType": "externalPlayerLink", "clientId": "tv-ana",
			"torrent": map[string]any{"name": "torrent-" + hash, "infoHash": hash, "magnetLink": "magnet:?xt=urn:btih:" + hash},
		})
		require.Equal(t, http.StatusOK, code, res)
	}
	start("hash1d")
	start("hash1e")
	newest, ok := viewers.Get("tv-ana")
	require.True(t, ok)

	code, _ = env.call(http.MethodPost, "/api/v1/playback-manager/manual-tracking/cancel", "tv-ana", tok,
		map[string]any{"mediaId": 1, "episodeNumber": 1})
	require.Equal(t, http.StatusOK, code)
	after, ok := viewers.Get("tv-ana")
	require.True(t, ok, "the newest start's session goes on")
	require.Equal(t, newest.ID, after.ID)
}
