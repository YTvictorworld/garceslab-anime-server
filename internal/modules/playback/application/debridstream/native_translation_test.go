package debridstream

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"seanime/internal/events"
	subtranslate "seanime/internal/modules/subtranslate/contracts"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (subtitle translation in the web player): the browser's built-in player never
// gets the external player link payload, so after its stream starts it gets the file's
// translation state in its own event, only for the client that started it.

// startNative starts a stream of a chosen file in the built-in player of client "web".
func startNative(t *testing.T, repo *Repository, provider *scriptedProvider, hash string) *fakePlayer {
	t.Helper()
	player := &fakePlayer{}
	repo.directStreamManager = player
	require.NoError(t, repo.StartStream(profileCtx(5), &StartStreamOptions{MediaId: 1, EpisodeNumber: 3, AniDBEpisode: "3",
		Torrent: charTorrent(hash), FileId: "7", ClientId: "web", PlaybackType: PlaybackTypeNativePlayer}))
	waitFor(t, "the link request", func() bool { return provider.isWaiting("item-" + hash) })
	close(provider.gate("item-" + hash))
	waitFor(t, "the player", func() bool {
		for _, c := range player.all() {
			if len(c) > 16 && c[:17] == "PlayDebridStream " {
				return true
			}
		}
		return false
	})
	return player
}

func nativeTranslationEvents(ws *recordingWS) []recordedEvent {
	var out []recordedEvent
	for _, e := range ws.all() {
		if e.kind == events.NativePlayerSubtitleTranslation {
			out = append(out, e)
		}
	}
	return out
}

func TestNativePlayerGetsTheSubtitleTranslationState(t *testing.T) {
	provider := newScriptedProvider()
	repo, ws, _ := newSessionTestRepo(t, provider)
	var mu sync.Mutex
	var got subtranslate.FileRequest
	repo.SetSubtitleStatus(func(_ context.Context, req subtranslate.FileRequest) subtranslate.JobStatus {
		mu.Lock()
		got = req
		mu.Unlock()
		return subtranslate.JobStatus{State: subtranslate.StateTranslating, JobID: "j1", Progress: 10,
			Track: &subtranslate.Track{Number: 90001, Title: "Español latino (traducción automática)", Lang: "es-419"}}
	})

	startNative(t, repo, provider, "aaa")

	waitFor(t, "the translation state", func() bool { return len(nativeTranslationEvents(ws)) == 1 })
	ev := nativeTranslationEvents(ws)[0]
	assert.Equal(t, "web", ev.client, "only the client that started the stream")
	payload := ev.payload.(NativePlayerSubtitleTranslationPayload)
	assert.Equal(t, 1, payload.MediaId)
	assert.Equal(t, 3, payload.EpisodeNumber)
	data, err := json.Marshal(payload)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"subtitleTranslation":{"state":"translating","jobId":"j1"`)
	// The browser never sees the debrid service, the release or the link.
	assert.NotContains(t, string(data), "torbox")
	assert.NotContains(t, string(data), "aaa")
	assert.NotContains(t, string(data), "item-")

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, subtranslate.FileRequest{ProfileID: 5, ClientID: "web", Provider: "torbox", InfoHash: "aaa", FileID: "7",
		MediaID: 1, Episode: 3, Position: -1}, got)
}

// Without the translation port nothing new is sent (the server without the module, or the
// characterization of the start).
func TestNativePlayerWithoutTranslationPortGetsNothing(t *testing.T) {
	provider := newScriptedProvider()
	repo, ws, _ := newSessionTestRepo(t, provider)

	startNative(t, repo, provider, "bbb")

	waitFor(t, "the stream ready state", func() bool {
		for _, e := range ws.all() {
			if e.kind == events.DebridStreamState {
				if st, ok := e.payload.(StreamState); ok && st.Status == StreamStatusReady {
					return true
				}
			}
		}
		return false
	})
	time.Sleep(50 * time.Millisecond)
	assert.Empty(t, nativeTranslationEvents(ws))
}

// A state that never comes is dropped after the limit (the goroutine ends with it); playback was
// never held up by it.
func TestNativePlayerSlowTranslationStateIsDropped(t *testing.T) {
	setTestTune(t, func(tu *tunables) { tu.nativeSubtitleStatus = 30 * time.Millisecond })
	provider := newScriptedProvider()
	repo, ws, _ := newSessionTestRepo(t, provider)
	release := make(chan struct{})
	defer close(release)
	returned := make(chan struct{})
	repo.SetSubtitleStatus(func(ctx context.Context, _ subtranslate.FileRequest) subtranslate.JobStatus {
		defer close(returned)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return subtranslate.JobStatus{State: subtranslate.StateReady}
	})

	startNative(t, repo, provider, "ccc")

	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("the translation state call was not cancelled at the limit")
	}
	time.Sleep(50 * time.Millisecond)
	assert.Empty(t, nativeTranslationEvents(ws))
}
