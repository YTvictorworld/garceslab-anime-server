package mediastream

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Review of #376: before the transcode folder is known, the playback sessions' folders (segments,
// the file cache) went to the system's temporary folder, a RAM disk in the container. They now go
// to the transcode folder's default in the app data folder.
func TestPlaybackDirFallsBackToTheDataFolder(t *testing.T) {
	r := &Repository{dataDir: "/data"}
	require.Equal(t, filepath.Join("/data", "cache", "transcode", "playback-sources"), r.PlaybackSourcesDir())
	r.transcodeDir = "/elsewhere/transcode"
	require.Equal(t, filepath.Join("/elsewhere/transcode", "playback-sources"), r.PlaybackSourcesDir())
	require.Equal(t, filepath.Join(os.TempDir(), "garceslab-transcode", "playback-sources"), (&Repository{}).PlaybackSourcesDir(), "only without a data folder")
}
