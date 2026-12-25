package host

// A debrid stream played through the server (the browser's player, "nativeplayer") from outside
// the home network needs a server password (#100): through the real routes, the start is refused
// with PASSWORD_REQUIRED before it takes a viewing slot, while the TV's starts and the home
// network's are unchanged.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/events"
	"seanime/internal/modules/playback/application/debridstream"
	"seanime/internal/modules/playback/infrastructure/directstream"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/testmocks"
	"seanime/internal/util"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// callFrom is env.call from another address (the tailnet, the home network), with the server
// password's token when given.
func callFrom(env *profilesTestEnv, remote, passwordHash, client, token string, body any) (int, string) {
	env.t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:43211/api/v1/debrid/stream/start", strings.NewReader(string(b)))
	req.RemoteAddr = remote
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(clientIdHeaderName, client)
	req.Header.Set(clientIdProofHeaderName, generateClientIdentityProof(env.app, client))
	if token != "" {
		req.Header.Set(profiles.HeaderName, token)
	}
	if passwordHash != "" {
		req.Header.Set("X-Seanime-Token", passwordHash)
	}
	rec := httptest.NewRecorder()
	env.e.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func startBody(client string, mediaID int, playbackType string) map[string]any {
	hash := fmt.Sprintf("hash%d", mediaID)
	return map[string]any{
		"mediaId": mediaID, "episodeNumber": 1, "aniDBEpisode": "1", "fileId": "1",
		"playbackType": playbackType, "clientId": client,
		"torrent": map[string]any{"name": "torrent-" + hash, "infoHash": hash, "magnetLink": "magnet:?xt=urn:btih:" + hash},
	}
}

// newBrowserPlaybackEnv is newViewersEnv with the server's player, whose debrid links answer 404
// (the start then fails after the checks, as in TestFailedBuiltInPlayerStartFreesItsViewingSlot).
func newBrowserPlaybackEnv(t *testing.T) (*profilesTestEnv, *fakeDirectProvider) {
	t.Helper()
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "gone", http.StatusNotFound)
	}))
	t.Cleanup(cdn.Close)
	env, _, provider := newViewersEnvWith(t, func(env *profilesTestEnv) debridstream.DirectStreams {
		logger := zerolog.Nop()
		return directstream.NewManager(directstream.NewManagerOptions{
			Logger:              &logger,
			WSEventManager:      events.NewMockWSEventManager(&logger),
			MetadataProviderRef: util.NewRef[metadata_provider.Provider](testmocks.NewFakeMetadataProviderBuilder().Build()),
			PlatformRef:         env.app.AnilistPlatformRef,
			IsOfflineRef:        util.NewRef(false),
		})
	})
	provider.mu.Lock()
	provider.linkBase = cdn.URL + "/"
	provider.mu.Unlock()
	return env, provider
}

func TestBrowserPlaybackFromOutsideNeedsServerPassword(t *testing.T) {
	env, provider := newBrowserPlaybackEnv(t)
	viewers := env.app.ViewerSessions()
	_, token := env.session("Ana", "web-ana")
	_, tvToken := env.session("Bob", "tv-bob")

	// From the tailnet, no server password: refused before taking a slot.
	code, body := callFrom(env, "100.64.1.10:50000", "", "web-ana", token, startBody("web-ana", 1, "nativeplayer"))
	assert.Equal(t, http.StatusForbidden, code)
	assert.Contains(t, body, "PASSWORD_REQUIRED")
	assert.Equal(t, 0, viewers.Count(), "no viewing slot taken")

	// The TV's start from the tailnet (its player gets the link) is unchanged.
	close(provider.gate("item-hash2"))
	code, body = callFrom(env, "100.64.1.11:50000", "", "tv-bob", tvToken, startBody("tv-bob", 2, "externalPlayerLink"))
	assert.Equal(t, http.StatusOK, code, body)

	// From the home network, the browser's start passes the check (here the relayed lane is the
	// next step; whatever it answers, it isn't PASSWORD_REQUIRED).
	close(provider.gate("item-hash3"))
	code, body = callFrom(env, "192.168.1.20:50000", "", "web-ana", token, startBody("web-ana", 3, "nativeplayer"))
	assert.NotContains(t, body, "PASSWORD_REQUIRED", "code %d", code)
}

func TestBrowserPlaybackFromOutsideWithServerPassword(t *testing.T) {
	env, provider := newBrowserPlaybackEnv(t)
	env.app.Config.Server.Password = "test-password"
	env.app.ServerPasswordHash = util.HashSHA256Hex("test-password")
	_, token := env.session("Ana", "web-ana")

	// Without the password: the password middleware refuses it first.
	code, _ := callFrom(env, "100.64.1.10:50000", "", "web-ana", token, startBody("web-ana", 1, "nativeplayer"))
	require.Equal(t, http.StatusUnauthorized, code)

	// With it: the start goes on.
	close(provider.gate("item-hash1"))
	code, body := callFrom(env, "100.64.1.10:50000", env.app.ServerPasswordHash, "web-ana", token, startBody("web-ana", 1, "nativeplayer"))
	assert.NotEqual(t, http.StatusForbidden, code, body)
	assert.NotContains(t, body, "PASSWORD_REQUIRED")
}
