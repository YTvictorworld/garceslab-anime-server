package mediastream

import (
	"os"
	"path/filepath"

	"seanime/internal/database/models"
	"seanime/internal/modules/playback/infrastructure/transcoder/cassette"
)

// The browsers' playback sessions (#100, step 10) have a converter of their own: it only copies
// (repackaging, converting the audio), on the CPU, whatever the transcoding settings say about
// the local files' transcoder; it takes the settings' ffmpeg and ffprobe paths. It is made on
// first use and kept until ClosePlaybackCassette (a settings save doesn't restart it: the
// sessions it serves go on).

// PlaybackCassette returns the playback sessions' converter, making it on first use.
func (r *Repository) PlaybackCassette() (*cassette.Cassette, error) {
	r.playbackMu.Lock()
	defer r.playbackMu.Unlock()
	if r.playbackCassette != nil {
		return r.playbackCassette, nil
	}
	settings := &models.MediastreamSettings{}
	if s, ok := r.currentSettings().Get(); ok && s != nil {
		settings = s
	}
	settings = settings.WithDefaultExecutablePaths()
	c, err := cassette.New(&cassette.NewCassetteOptions{
		Logger:      r.logger,
		HwAccelKind: "cpu",
		TempOutDir:  filepath.Join(r.playbackDir(), "playback-sessions"),
		FfmpegPath:  settings.FfmpegPath,
		FfprobePath: settings.FfprobePath,
		FFprobe:     r.mediaInfoExtractor.FFprobe(),
		DiskBudget:  r.disk,
	})
	if err != nil {
		return nil, err
	}
	r.playbackCassette = c
	return c, nil
}

// playbackDir is the transcode folder (on the data volume, cache.transcodeDir). Before the
// module is initialised it is that folder's default in the app data folder (on disk: the
// system's temporary folder is a RAM disk in the container), and the system's temporary folder
// only without a data folder (tests).
func (r *Repository) playbackDir() string {
	_, dir := r.dirs()
	switch {
	case dir != "":
		return dir
	case r.dataDir != "":
		return filepath.Join(r.dataDir, "cache", "transcode")
	}
	return filepath.Join(os.TempDir(), "garceslab-transcode")
}

// PlaybackSourcesDir is where the playback sessions' file cache goes (#100: the loopback source's
// pieces): on disk next to the segments, not in the system's temporary folder (a RAM disk in the
// container).
func (r *Repository) PlaybackSourcesDir() string {
	return filepath.Join(r.playbackDir(), "playback-sources")
}

// ClosePlaybackCassette stops the playback sessions' converter (the server's shutdown).
func (r *Repository) ClosePlaybackCassette() {
	r.playbackMu.Lock()
	c := r.playbackCassette
	r.playbackCassette = nil
	r.playbackMu.Unlock()
	if c != nil {
		c.Destroy()
	}
}

// CurrentSettings is the transcoding settings the module was last started with (nil: none yet),
// with the default executable paths filled in.
func (r *Repository) CurrentSettings() *models.MediastreamSettings {
	if s, ok := r.currentSettings().Get(); ok {
		return s
	}
	return nil
}

// SetOnSettingsChanged sets what runs after each settings (re)load (the video converter's
// self-check, #100: it runs again when the conversion setting changes).
func (r *Repository) SetOnSettingsChanged(f func()) {
	r.stateMu.Lock()
	r.onSettingsChanged = f
	r.stateMu.Unlock()
}
