package handlers

// Characterization test of the mediastream routes (refactor step S-15, PR 3b of the grouped
// refactor): the transcoder's settings, the stream requests and the file routes the TV and the web
// call, with nothing loaded and without ffmpeg. It locks the answers (status, body and the
// no-cache headers) before mediastream moves to the playback module as its transcoder adapter and
// its settings cache becomes a settings store. Regenerate the golden file only on purpose:
//
//	go test ./internal/handlers -run Characterization -update-golden

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	mediastream "seanime/internal/modules/playback/infrastructure/transcoder"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/util/filecache"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCharacterizationMediastreamEndpoints(t *testing.T) {
	env, _ := newM2Env(t)
	// The mediastream settings are cached in a package variable of the database (until they move
	// to a settings store): start and end empty, so the answers don't depend on the tests that
	// ran before in this process.
	clearCache := func() {
		if cached, ok := env.app.Database.GetMediastreamSettings(); ok {
			env.app.Database.ReplaceCachedMediastreamSettings(cached, nil)
		}
	}
	clearCache()
	t.Cleanup(clearCache)
	cacheDir := t.TempDir()
	env.app.Config.Cache.Dir = cacheDir
	env.app.Config.Cache.TranscodeDir = filepath.Join(cacheDir, "transcode")
	cacher, err := filecache.NewCacher(filepath.Join(cacheDir, "files"))
	require.NoError(t, err)
	env.app.FileCacher = cacher
	env.app.MediastreamRepository = mediastream.NewRepository(&mediastream.NewRepositoryOptions{
		Logger:         env.app.Logger,
		WSEventManager: env.app.WSEventManager,
		FileCacher:     env.app.FileCacher,
	})
	_, tok := env.session("Ana", "tv")
	r := &charRecorder{env: env}

	// A video outside the library (the library has no paths in these tests).
	video := filepath.Join(t.TempDir(), "episode.mkv")
	require.NoError(t, os.WriteFile(video, []byte("not really a video"), 0o644))
	r.replace = map[string]string{video: "<video>", cacheDir: "<cache>"}

	r.do("GET", "/api/v1/mediastream/settings", "tv", tok, nil)
	r.do("PATCH", "/api/v1/mediastream/settings", "tv", tok, map[string]any{"settings": map[string]any{
		"transcodeEnabled": false, "transcodeHwAccel": "cpu", "transcodePreset": "fast", "disableAutoSwitchToDirectPlay": true,
	}})
	r.do("GET", "/api/v1/mediastream/settings", "tv", tok, nil)
	for _, st := range []string{"direct", "transcode", "optimized", "bogus"} {
		r.do("POST", "/api/v1/mediastream/request", "tv", tok, map[string]any{"path": video, "streamType": st, "clientId": "tv"})
		r.do("POST", "/api/v1/mediastream/preload", "tv", tok, map[string]any{"path": video, "streamType": st})
	}
	r.do("POST", "/api/v1/mediastream/shutdown-transcode", "tv", tok, nil)
	r.do("POST", "/api/v1/mediastream/shutdown-transcode", "tv", tok, nil)
	r.do("GET", "/api/v1/mediastream/local-subtitles?path="+video, "tv", tok, nil)

	// The file routes answer with raw bodies and their own headers.
	for _, p := range []string{
		"/api/v1/mediastream/direct",
		"/api/v1/mediastream/transcode/master.m3u8",
		"/api/v1/mediastream/subs/0.ass",
		"/api/v1/mediastream/att/font.ttf",
		"/api/v1/mediastream/file?path=" + video,
	} {
		code, body, hdr := rawWithHeaders(r, "GET", p, "tv", tok)
		fmt.Fprintf(&r.out, "GET %s -> %s\ncache-control=%q pragma=%q expires=%q content-type=%q\n%s\n\n",
			p, http.StatusText(code), hdr.Get("Cache-Control"), hdr.Get("Pragma"), hdr.Get("Expires"), hdr.Get("Content-Type"), body)
	}

	// The video's path is a temporary folder, and what ffprobe says depends on the machine (CI has
	// no ffprobe): keep only that it failed.
	out := strings.ReplaceAll(r.out.String(), video, "<video>")
	out = regexp.MustCompile(`(?m)error running ffprobe.*"$`).ReplaceAllString(out, "error running ffprobe <...>\"")
	r.out.Reset()
	r.out.WriteString(out)
	r.check(t, "mediastream_characterization.golden")
}

// rawWithHeaders is charRecorder.raw with the response headers.
func rawWithHeaders(r *charRecorder, method, path, clientID, token string) (int, string, http.Header) {
	req := httptest.NewRequest(method, "http://127.0.0.1:43211"+path, nil)
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set(clientIdHeaderName, clientID)
	req.Header.Set(clientIdProofHeaderName, generateClientIdentityProof(r.env.app, clientID))
	if token != "" {
		req.Header.Set(profiles.HeaderName, token)
	}
	rec := httptest.NewRecorder()
	r.env.e.ServeHTTP(rec, req)
	body := rec.Body.String()
	for from, to := range r.replace {
		body = strings.ReplaceAll(body, from, to)
	}
	return rec.Code, body, rec.Header()
}
