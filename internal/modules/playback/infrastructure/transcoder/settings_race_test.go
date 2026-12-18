package mediastream

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/util/filecache"
	"sync"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Regression test: saving the transcoding settings restarts the transcoder (InitializeModules, on
// the save's goroutine) while the player's requests read it: the HLS playlists and segments, the
// subtitles and fonts, the direct play file, a shutdown. The settings, the cassette, the folders
// and the loaded file were read and written without a lock, a data race (this test fails with
// go test -race before the fix), and a request could call a cassette that was just removed
// (MustGet panics). Run it with -race.
func TestTranscoderRestartWhileServingRequests(t *testing.T) {
	logger := zerolog.Nop()
	dir := t.TempDir()
	cacher, err := filecache.NewCacher(filepath.Join(dir, "files"))
	require.NoError(t, err)
	video := filepath.Join(dir, "episode.mkv")
	require.NoError(t, os.WriteFile(video, []byte("not really a video"), 0o644))

	r := NewRepository(&NewRepositoryOptions{Logger: &logger, WSEventManager: events.NewMockWSEventManager(&logger), FileCacher: cacher})
	settings := func(on bool) *models.MediastreamSettings {
		// A missing ffmpeg and ffprobe: nothing here may run them.
		return &models.MediastreamSettings{TranscodeEnabled: on, TranscodeHwAccel: "cpu", FfmpegPath: "/nonexistent/ffmpeg", FfprobePath: "/nonexistent/ffprobe"}
	}
	r.InitializeModules(settings(true), dir, filepath.Join(dir, "transcode"))
	t.Cleanup(func() {
		if tc, ok := r.currentTranscoder(); ok {
			tc.Destroy()
		}
	})

	e := echo.New()
	serve := func(path string, f func(echo.Context) error) {
		c := e.NewContext(httptest.NewRequest("GET", "/api/v1/mediastream/"+path, nil), httptest.NewRecorder())
		c.SetParamNames("*")
		c.SetParamValues(path)
		_ = f(c)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() { // settings saves
		defer wg.Done()
		defer close(stop)
		for i := 0; i < 40; i++ {
			r.InitializeModules(settings(i%2 == 0), dir, filepath.Join(dir, "transcode"))
		}
	}()
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() { // the player's requests
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				_ = r.IsInitialized()
				_ = r.TranscoderIsInitialized()
				serve("master.m3u8", func(c echo.Context) error { return r.ServeEchoTranscodeStream(c, "client") })
				serve("0.ass", r.ServeEchoExtractedSubtitles)
				serve("font.ttf", r.ServeEchoExtractedAttachments)
				serve("direct", func(c echo.Context) error { return r.ServeEchoDirectPlay(c, "client") })
				_, _ = r.RequestTranscodeStream(video, "client")
				r.ShutdownTranscodeStream("client")
				r.ClearTranscodeDir()
			}
		}()
	}
	wg.Wait()
}
