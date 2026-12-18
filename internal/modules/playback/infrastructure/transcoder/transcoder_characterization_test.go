package mediastream

// Characterization test of the transcoder adapter (the mediastream repository with its cassette)
// before refactor step S-15 (d) moves it into the playback module as infrastructure/transcoder,
// behind the Transcoder port. It goes through the repository's public methods as the routes call
// them, without ffmpeg: the media information comes from the file cache and the keyframes from
// the transcoder's disk cache, as they would after a first run. It locks the answers of a
// transcode and a direct play request, the HLS master and index playlists, the errors of bad
// paths and of a transcoder that isn't on, and what a shutdown does. Regenerate the golden file
// only on purpose:
//
//	go test ./internal/mediastream -run Characterization -update-golden

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
	"seanime/internal/util/filecache"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

func TestCharacterizationTranscoder(t *testing.T) {
	logger := zerolog.Nop()
	ws := events.NewMockWSEventManager(&logger)
	cacheDir := t.TempDir()
	transcodeDir := filepath.Join(cacheDir, "transcode")
	cacher, err := filecache.NewCacher(filepath.Join(cacheDir, "files"))
	require.NoError(t, err)

	video := filepath.Join(t.TempDir(), "episode.mkv")
	require.NoError(t, os.WriteFile(video, []byte("not really a video"), 0o644))
	hash, err := videofile.GetHashFromPath(video)
	require.NoError(t, err)

	// What ffprobe found on a first run, kept in the file cache (MediaInfoExtractor.GetInfo).
	str := func(s string) *string { return &s }
	info := &videofile.MediaInfo{
		Sha: hash, Path: video, Extension: "mkv", Duration: 9.5, Container: str("matroska"),
		Video: &videofile.Video{Codec: "h264", MimeCodec: str("avc1.640028"), Width: 1920, Height: 1080, Bitrate: 6_000_000, PixFmt: "yuv420p"},
		Audios: []videofile.Audio{
			{Index: 0, Language: str("jpn"), Codec: "aac", IsDefault: true, Channels: 2},
			{Index: 1, Title: str("English"), Language: str("eng"), Codec: "ac3", Channels: 6},
		},
	}
	require.NoError(t, cacher.Set(filecache.NewBucket(fmt.Sprintf("mediastream_mediainfo_%s", hash), 24*7*52*time.Hour), hash, info))

	var out strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	clean := func(s string) string {
		s = strings.ReplaceAll(s, video, "<video>")
		s = strings.ReplaceAll(s, hash, "<hash>")
		return strings.ReplaceAll(s, cacheDir, "<cache>")
	}
	errStr := func(err error) string {
		if err == nil {
			return "<nil>"
		}
		return clean(err.Error())
	}
	container := func(mc *MediaContainer) string {
		if mc == nil {
			return "<nil>"
		}
		js, err := json.Marshal(mc)
		require.NoError(t, err)
		return clean(string(js))
	}
	r := NewRepository(&NewRepositoryOptions{Logger: &logger, WSEventManager: ws, FileCacher: cacher})
	t.Cleanup(func() {
		if r.transcoder.IsPresent() {
			r.transcoder.MustGet().Destroy()
		}
	})
	e := echo.New()
	serve := func(path string, query string) {
		target := "/api/v1/mediastream/transcode/" + path
		if query != "" {
			target += "?" + query
		}
		rec := httptest.NewRecorder()
		c := e.NewContext(httptest.NewRequest(http.MethodGet, target, nil), rec)
		c.SetParamNames("*")
		c.SetParamValues(path)
		err := r.ServeEchoTranscodeStream(c, "client-1")
		w("GET transcode/%s?%s -> err=%s status=%d body:\n%s", path, query, errStr(err), rec.Code, clean(rec.Body.String()))
	}

	w("== before the settings are loaded")
	w("initialized=%v transcoder=%v", r.IsInitialized(), r.TranscoderIsInitialized())
	mc, err := r.RequestTranscodeStream(video, "client-1")
	w("RequestTranscodeStream -> %s err=%s", container(mc), errStr(err))
	mc, err = r.RequestDirectPlay(video, "client-1")
	w("RequestDirectPlay -> %s err=%s", container(mc), errStr(err))
	w("RequestPreloadTranscodeStream err=%s", errStr(r.RequestPreloadTranscodeStream(video)))
	w("RequestPreloadDirectPlay err=%s", errStr(r.RequestPreloadDirectPlay(video)))
	serve("master.m3u8", "")

	w("== transcoding off")
	// A missing ffmpeg and ffprobe: nothing here may run them.
	r.InitializeModules(&models.MediastreamSettings{TranscodeEnabled: false, TranscodeHwAccel: "cpu", FfmpegPath: "/nonexistent/ffmpeg", FfprobePath: "/nonexistent/ffprobe"}, cacheDir, transcodeDir)
	w("initialized=%v transcoder=%v", r.IsInitialized(), r.TranscoderIsInitialized())
	mc, err = r.RequestTranscodeStream(video, "client-1")
	w("RequestTranscodeStream -> %s err=%s", container(mc), errStr(err))
	serve("master.m3u8", "")
	mc, err = r.RequestDirectPlay(video, "client-1")
	w("RequestDirectPlay -> %s err=%s", container(mc), errStr(err))

	w("== transcoding on (cpu)")
	r.InitializeModules(&models.MediastreamSettings{TranscodeEnabled: true, TranscodeHwAccel: "cpu", TranscodePreset: "fast", FfmpegPath: "/nonexistent/ffmpeg", FfprobePath: "/nonexistent/ffprobe"}, cacheDir, transcodeDir)
	w("initialized=%v transcoder=%v", r.IsInitialized(), r.TranscoderIsInitialized())
	_, statErr := os.Stat(filepath.Join(transcodeDir, "streams"))
	w("stream dir created=%v", statErr == nil)
	mc, err = r.RequestTranscodeStream(video, "client-1")
	w("RequestTranscodeStream -> %s err=%s", container(mc), errStr(err))
	w("RequestPreloadTranscodeStream err=%s", errStr(r.RequestPreloadTranscodeStream(video)))

	// The keyframes of a first run, in the transcoder's disk cache.
	kfDir := filepath.Join(transcodeDir, "streams", hash)
	require.NoError(t, os.MkdirAll(kfDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(kfDir, "keyframes.json"), []byte(`{"sha":"`+hash+`","keyframes":[0,2.002,4.004,6.006,8.008],"isDone":true}`), 0o644))

	serve("master.m3u8", "")
	serve("master.m3u8", "token=abc")
	serve("1080p/index.m3u8", "")
	serve("720p/index.m3u8", "token=abc")
	serve("original/index.m3u8", "")
	serve("audio/0/index.m3u8", "")
	serve("audio/1/index.m3u8", "token=abc")
	for _, bad := range []string{"999p/index.m3u8", "a/b/index.m3u8", "audio/x/index.m3u8", "audio/0/1/index.m3u8",
		"1080p/segment-x.ts", "720p/a/segment-1.ts", "audio/x/segment-1.ts", "audio/0/seg.ts", "nothing", ""} {
		serve(bad, "")
	}

	w("== direct play while transcoding is on")
	mc, err = r.RequestDirectPlay(video, "client-1")
	w("RequestDirectPlay -> %s err=%s", container(mc), errStr(err))
	serve("master.m3u8", "")

	w("== shutdown")
	r.ShutdownTranscodeStream("client-1")
	w("initialized=%v transcoder=%v", r.IsInitialized(), r.TranscoderIsInitialized())
	serve("master.m3u8", "")
	mc, err = r.RequestTranscodeStream(video, "client-1")
	w("RequestTranscodeStream again -> %s err=%s", container(mc), errStr(err))
	r.ShutdownTranscodeStream("client-1")
	r.ShutdownTranscodeStream("client-1") // nothing loaded: does nothing

	w("== clearing the transcode directory")
	require.NoError(t, os.WriteFile(filepath.Join(transcodeDir, "leftover.ts"), []byte("x"), 0o644))
	r.ClearTranscodeDir()
	entries, err := os.ReadDir(transcodeDir)
	require.NoError(t, err)
	w("entries after clear=%d", len(entries))
	r.CacheWasCleared()

	w("== websocket events")
	for _, ev := range ws.Events() {
		js, _ := json.Marshal(ev.Payload)
		w("%s %s", ev.Type, js)
	}

	checkTranscoderGolden(t, "transcoder_characterization.golden", out.String())
}

func checkTranscoderGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, []byte(got), 0o644))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), got, "the transcoder's answers changed (golden file %s)", path)
}
