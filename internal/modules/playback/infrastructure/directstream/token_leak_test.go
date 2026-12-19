package directstream

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"seanime/internal/events"
	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	"seanime/internal/modules/playback/infrastructure/mediacore"
	"seanime/internal/modules/playback/infrastructure/nativeplayer"
	"seanime/internal/modules/playback/infrastructure/videocore"
	"seanime/internal/player"
	"seanime/internal/util"
	"seanime/internal/util/result"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// fakeLinkToken stands for the token a debrid service (TorBox) puts in its download links. It is
// fake; it must never reach a log line or an event sent to a player (#278).
const fakeLinkToken = "FAKELINKTOKEN278"

// syncBuffer is a log sink that the test can read while streams log from other goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// tokenLinkServer answers HEAD as a Matroska file of the given type, and drops every GET (the
// link expired half-way), so the reads fail with Go's error, which quotes the whole link.
func tokenLinkServer(t *testing.T, contentType string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead && contentType != "" {
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Content-Length", "4096")
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newTokenLeakStream(t *testing.T, link string) (*DebridStream, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	logger := zerolog.New(logs).Level(zerolog.TraceLevel)
	m := &Manager{Logger: &logger, playbackCtx: t.Context()}
	return &DebridStream{
		httpBaseStream: httpBaseStream{
			streamUrl: link,
			BaseStream: BaseStream{
				manager: m, logger: &logger, clientId: "tv",
				subtitleEventCache:    result.NewMap[string, *mkvparser.SubtitleEvent](),
				activeSubtitleStreams: result.NewMap[string, *SubtitleStream](),
			},
		},
		streamReadyCh: make(chan struct{}),
	}, logs
}

// #278: the stream info, content type and playback info steps log and return errors without the
// download link's token, whatever goes wrong with the link.
func TestDebridLinkTokenNeverReachesStreamLogsOrErrors(t *testing.T) {
	cases := []struct {
		name, contentType, path string
	}{
		{"the link is dropped", "", "/dl/file.mkv"},
		{"the link is an archive", "", "/dl/file.zip"},
		{"the link is not a video", "text/html", "/dl/file.mkv"},
		{"the metadata is read", "video/x-matroska", "/dl/file.mkv"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := tokenLinkServer(t, tc.contentType)
			link := srv.URL + tc.path + "?token=" + fakeLinkToken + "&id=1"
			stream, logs := newTokenLeakStream(t, link)

			_ = stream.LoadContentType()
			_, err := stream.LoadPlaybackInfo()
			if err != nil {
				require.NotContains(t, err.Error(), fakeLinkToken, "the playback info error shows the token")
			}
			require.NotEmpty(t, logs.String(), "the stream should log something")
			require.NotContains(t, logs.String(), fakeLinkToken, "a log line shows the token")
		})
	}
}

// #278: an error that reaches the player when a stream fails to load (it is shown on the TV)
// never carries the download link's token, even when the error that caused it did.
func TestStreamLoadErrorSentToThePlayerNeverShowsTheToken(t *testing.T) {
	logger := zerolog.Nop()
	ws := events.NewMockWSEventManager(&logger)
	videoCore := videocore.New(videocore.NewVideoCoreOptions{WsEventManager: ws, Logger: &logger})
	nativePlayer := nativeplayer.New(nativeplayer.NewNativePlayerOptions{WsEventManager: ws, Logger: &logger, VideoCore: videoCore})
	coordinator := mediacore.NewCoordinator(mediacore.NewCoordinatorOptions{
		Logger:       &logger,
		IsOfflineRef: util.NewRef(false),
		Backends:     map[player.Target]mediacore.Backend{player.TargetVideoCore: videocore.NewAdapter(videoCore, nativePlayer)},
	})
	t.Cleanup(videoCore.Shutdown)
	t.Cleanup(func() { _ = coordinator.Close() })
	m := NewManager(NewManagerOptions{Logger: &logger, WSEventManager: ws, NativePlayer: nativePlayer, VideoCore: videoCore, MediacoreCoordinator: coordinator})

	stream := &DebridStream{httpBaseStream: httpBaseStream{BaseStream: BaseStream{
		manager: m, logger: &logger, clientId: "tv",
		subtitleEventCache:    result.NewMap[string, *mkvparser.SubtitleEvent](),
		activeSubtitleStreams: result.NewMap[string, *SubtitleStream](),
	}}}
	m.playbackMu.Lock()
	m.currentStream = mo.Some[Stream](stream)
	m.preparingTarget = PlaybackTargetVideoCore
	m.playbackMu.Unlock()

	cause := fmt.Errorf(`Get "https://dl.example/d/file.mkv?token=%s": EOF`, fakeLinkToken)
	m.preStreamError(stream, fmt.Errorf("failed to load playback info: %w", cause))

	var sent string
	for _, e := range ws.Events() {
		b, _ := json.Marshal(e.Payload)
		if strings.Contains(string(b), `"type":"error"`) {
			sent = string(b)
		}
	}
	require.NotEmpty(t, sent, "the player should hear the error")
	require.Contains(t, sent, "failed to load playback info", "the plain reason is kept")
	require.NotContains(t, sent, fakeLinkToken, "the error sent to the player shows the token")
}
