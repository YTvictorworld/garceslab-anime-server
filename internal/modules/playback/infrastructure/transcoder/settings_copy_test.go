package mediastream

import (
	"seanime/internal/database/models"
	"seanime/internal/modules/playback/infrastructure/transcoder/cassette"
	"seanime/internal/testutil"
	"sync"
	"testing"

	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// InitializeModules gets the cached settings value, which every reader shares (the settings
// handlers, the first setup, the status). It used to fill in the default ffmpeg and ffprobe paths
// by changing that value in place while others read it: a data race (#205). It now keeps a copy.
// This test fails with go test -race on the old code, and the "caller's value" checks fail on the
// old code even without -race.
func TestInitializeModulesDoesNotChangeTheCallersSettings(t *testing.T) {
	repo := &Repository{
		logger:     testutil.NewTestEnv(t).Logger(),
		settings:   mo.None[*models.MediastreamSettings](),
		transcoder: mo.None[*cassette.Cassette](),
	}
	shared := &models.MediastreamSettings{
		BaseModel:        models.BaseModel{ID: 1},
		TranscodeEnabled: false,
		FfmpegPath:       `"/opt/ffmpeg/bin/ffmpeg"`,
		FfprobePath:      "",
	}

	var wg, started sync.WaitGroup
	stop := make(chan struct{})
	for r := 0; r < 4; r++ {
		wg.Add(1)
		started.Add(1)
		go func() {
			defer wg.Done()
			_ = shared.FfmpegPath + shared.FfprobePath
			started.Done() // every reader has read once before InitializeModules runs
			for {
				select {
				case <-stop:
					return
				default:
				}
				_ = shared.FfmpegPath + shared.FfprobePath
			}
		}()
	}
	started.Wait()
	repo.InitializeModules(shared, t.TempDir(), t.TempDir())
	close(stop)
	wg.Wait()

	assert.Equal(t, `"/opt/ffmpeg/bin/ffmpeg"`, shared.FfmpegPath, "the caller's value doesn't change")
	assert.Equal(t, "", shared.FfprobePath, "the caller's value doesn't change")

	got, ok := repo.settings.Get()
	require.True(t, ok)
	assert.NotSame(t, shared, got)
	assert.Equal(t, "/opt/ffmpeg/bin/ffmpeg", got.FfmpegPath, "the module cleans the path")
	assert.Equal(t, "ffprobe", got.FfprobePath, "the module fills in the default")
}

func TestWithDefaultExecutablePaths(t *testing.T) {
	var none *models.MediastreamSettings
	assert.Nil(t, none.WithDefaultExecutablePaths())

	in := &models.MediastreamSettings{TranscodePreset: "fast", FfmpegPath: "", FfprobePath: `"/usr/bin/ffprobe"`}
	got := in.WithDefaultExecutablePaths()
	assert.Equal(t, "ffmpeg", got.FfmpegPath)
	assert.Equal(t, "/usr/bin/ffprobe", got.FfprobePath)
	assert.Equal(t, "fast", got.TranscodePreset, "the other fields are kept")
	assert.Equal(t, "", in.FfmpegPath, "the input doesn't change")
	assert.Equal(t, `"/usr/bin/ffprobe"`, in.FfprobePath, "the input doesn't change")
}
