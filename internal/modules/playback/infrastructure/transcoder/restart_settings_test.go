package mediastream

import (
	"os"
	"path/filepath"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/util/filecache"
	"sync/atomic"
	"testing"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// newTestRepository returns a repository started with settings, and a local "video" file.
func newTestRepository(t *testing.T, settings *models.MediastreamSettings) (*Repository, string) {
	t.Helper()
	logger := zerolog.Nop()
	dir := t.TempDir()
	cacher, err := filecache.NewCacher(filepath.Join(dir, "files"))
	require.NoError(t, err)
	video := filepath.Join(dir, "episode.mkv")
	require.NoError(t, os.WriteFile(video, []byte("not really a video"), 0o644))

	r := NewRepository(&NewRepositoryOptions{Logger: &logger, WSEventManager: events.NewMockWSEventManager(&logger), FileCacher: cacher})
	r.InitializeModules(settings, dir, filepath.Join(dir, "transcode"))
	t.Cleanup(func() {
		if tc, ok := r.currentTranscoder(); ok {
			tc.Destroy()
		}
	})
	return r, video
}

// transcodeSettings has a missing ffmpeg and ffprobe (nothing here may run them); the ffprobe path
// tells the settings apart in the running transcoder.
func transcodeSettings(ffprobePath string) *models.MediastreamSettings {
	return &models.MediastreamSettings{TranscodeEnabled: true, TranscodeHwAccel: "cpu", FfmpegPath: "/nonexistent/ffmpeg", FfprobePath: ffprobePath}
}

// pauseFirstRestart makes the next transcoder restart stop before it waits for its turn, until
// the returned resume is called. reached is closed when it stopped there.
func pauseFirstRestart(r *Repository) (reached <-chan struct{}, resume func()) {
	reachedCh, resumeCh := make(chan struct{}), make(chan struct{})
	var paused atomic.Bool // not a sync.Once: a second restart must not wait for the first
	r.beforeTranscoderRestart = func() {
		if paused.CompareAndSwap(false, true) {
			close(reachedCh)
			<-resumeCh
		}
	}
	return reachedCh, func() { close(resumeCh) }
}

// Regression test (#246): a transcode request (or a stream shutdown) restarts the transcoder, and
// so does a settings save, one after the other. The request read the settings before waiting for
// its turn, so a request that read settings A, then waited while a save of B restarted the
// transcoder, restarted it again with A: the saved settings B were not used.
func TestTranscoderRestartUsesTheSettingsSavedWhileItWaited(t *testing.T) {
	restarts := map[string]func(r *Repository, video string){
		"transcode request": func(r *Repository, video string) { _, _ = r.RequestTranscodeStream(video, "client") },
		"stream shutdown": func(r *Repository, video string) {
			r.playbackManager.mu.Lock() // a file is playing
			r.playbackManager.currentMediaContainer = mo.Some(&MediaContainer{Filepath: video, StreamType: StreamTypeTranscode})
			r.playbackManager.mu.Unlock()
			r.ShutdownTranscodeStream("client")
		},
	}
	for name, restart := range restarts {
		t.Run(name, func(t *testing.T) {
			r, video := newTestRepository(t, transcodeSettings("/nonexistent/ffprobe-A"))

			reached, resume := pauseFirstRestart(r)
			done := make(chan struct{})
			go func() {
				defer close(done)
				restart(r, video)
			}()
			<-reached // the request is about to restart the transcoder, A is the saved settings

			// A settings save of B restarts the transcoder meanwhile.
			r.InitializeModules(transcodeSettings("/nonexistent/ffprobe-B"), filepath.Dir(video), filepath.Join(filepath.Dir(video), "transcode"))

			resume()
			<-done

			tc, ok := r.currentTranscoder()
			require.True(t, ok)
			require.Equal(t, "/nonexistent/ffprobe-B", tc.GetSettings().FfprobePath, "the transcoder runs with old settings")
			require.Equal(t, "/nonexistent/ffprobe-B", r.currentSettings().MustGet().FfprobePath)
		})
	}
}
