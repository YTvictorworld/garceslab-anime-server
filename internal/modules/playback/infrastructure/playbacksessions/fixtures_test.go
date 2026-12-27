package playbacksessions

// The playback sessions end to end with real ffmpeg (#100, step 10): a generated test video
// behind a fake debrid link is opened through the loopback source, its decision made for a
// browser, its session served as HLS by the converter, its subtitles sent by the side channel.
//
//	MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/playbacksessions -run TestFixture -v

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"seanime/internal/modules/playback/application/playbacksession"
	matroska "seanime/internal/modules/playback/contracts/matroska"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/modules/playback/infrastructure/budget"
	"seanime/internal/modules/playback/infrastructure/loopback"
	"seanime/internal/modules/playback/infrastructure/playtoken"
	"seanime/internal/modules/playback/infrastructure/transcoder/cassette"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

type sink struct {
	mu     sync.Mutex
	events []*matroska.SubtitleEvent
}

func (s *sink) SubtitleEventsWithGen(_ string, events []*matroska.SubtitleEvent, _ string, _ int64, _ float64) {
	s.mu.Lock()
	s.events = append(s.events, events...)
	s.mu.Unlock()
}

func (s *sink) count() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.events) }

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
}

func chromeAAC() domain.ClientProfile {
	return domain.ClientProfile{
		Preset:     domain.PresetBrowser,
		Containers: []domain.Container{domain.ContainerMatroska, domain.ContainerMP4},
		Video: []domain.VideoSupport{{Codec: domain.VideoH264, MaxBitDepth: 8,
			Profiles: []domain.VideoProfile{domain.ProfileH264Main, domain.ProfileH264High}}},
		Audio:     []domain.AudioSupport{{Codec: domain.AudioAAC, MaxChannels: 6}},
		Subtitles: domain.SubtitleSupport{Text: true, ASS: true, Image: true},
		HLS:       domain.HLSMSE,
	}
}

func probeCodecs(t *testing.T, path string) []string {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name", "-of", "json", path).Output()
	require.NoError(t, err, path)
	var p struct {
		Streams []struct {
			CodecName string `json:"codec_name"`
		} `json:"streams"`
	}
	require.NoError(t, json.Unmarshal(out, &p))
	var codecs []string
	for _, s := range p.Streams {
		codecs = append(codecs, s.CodecName)
	}
	return codecs
}

func TestFixture_BrowserSessionsEndToEnd(t *testing.T) {
	if os.Getenv("MEDIA_FIXTURES") != "1" {
		t.Skip("set MEDIA_FIXTURES=1 to run the playback sessions with ffmpeg on the test videos")
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	dir := t.TempDir()
	out, err := exec.Command(filepath.Join(moduleRoot(t), "scripts/fixtures/make-transcode-fixtures.sh"), dir).CombinedOutput()
	require.NoError(t, err, "%s", out)

	debrid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != "FAKE-DEBRID-TOKEN" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, filepath.Join(dir, filepath.Base(r.URL.Path)))
	}))
	defer debrid.Close()

	logs := &logBuffer{}
	logger := zerolog.New(logs).Level(zerolog.TraceLevel)
	var lb *loopback.Server
	defer func() {
		if lb != nil {
			_ = lb.Close()
		}
	}()
	ffmpeg, _ := exec.LookPath("ffmpeg")
	ffprobe, _ := exec.LookPath("ffprobe")
	c, err := cassette.New(&cassette.NewCassetteOptions{Logger: &logger, HwAccelKind: "cpu", TempOutDir: t.TempDir(), FfmpegPath: ffmpeg, FfprobePath: ffprobe})
	require.NoError(t, err)
	defer c.Destroy()
	tokens, err := playtoken.New()
	require.NoError(t, err)
	subs := &sink{}
	svc := playbacksession.New(playbacksession.Options{
		Sources: &Sources{Logger: &logger, Loopback: func() (*loopback.Server, error) {
			if lb == nil {
				var err error
				lb, err = loopback.New(&logger, loopback.Options{CacheDir: t.TempDir()})
				return lb, err
			}
			return lb, nil
		}},
		Transcoder: &Transcoder{Cassette: func() (*cassette.Cassette, error) { return c, nil }},
		Subtitles:  &Subtitles{Sink: subs, Logger: &logger},
		Tokens:     tokens,
		Logger:     &Logger{Log: &logger},
	})
	defer svc.Close()
	link := func(name string) string { return debrid.URL + "/dl/" + name + "?token=FAKE-DEBRID-TOKEN" }
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	serve := func(view *playbacksession.View, client, rest string) (playbacksession.HLSAnswer, error) {
		_, q, _ := strings.Cut(view.PlayURL, "?token=")
		token, _, _ := strings.Cut(q, "&")
		prefix := playbacksession.HLSPrefix + view.SessionID + "/"
		return svc.Serve(ctx, playbacksession.HLSRequest{SessionID: view.SessionID, ClientID: client, Token: token, Path: prefix + rest, Rest: rest})
	}

	// E-AC-3 in Chrome: the audio is converted, the video copied.
	choice, err := svc.Choose(ctx, playbacksession.ChooseRequest{ClientID: "laptop", Link: link("h264-eac3.mkv"), Profile: chromeAAC(),
		Network: domain.NetworkLAN, AllowDirect: true})
	require.NoError(t, err)
	require.Equal(t, domain.PathAudio, choice.Decision.Path)
	require.NotNil(t, choice.Session)
	view := choice.Session

	master, err := serve(view, "laptop", "master.m3u8")
	require.NoError(t, err)
	require.Contains(t, master.Playlist, "./original/index.m3u8?token=")
	require.Contains(t, master.Playlist, "./audio/0/index.m3u8?token=")
	require.NotContains(t, master.Playlist, "FAKE-DEBRID-TOKEN")
	variant, err := serve(view, "laptop", "original/index.m3u8")
	require.NoError(t, err)
	require.Contains(t, variant.Playlist, "#EXT-X-TARGETDURATION:4")
	require.Contains(t, variant.Playlist, "segment-0.ts?token=")
	seg, err := serve(view, "laptop", "original/segment-0.ts")
	require.NoError(t, err)
	require.Equal(t, []string{"h264"}, probeCodecs(t, seg.File))
	aseg, err := serve(view, "laptop", "audio/0/segment-1.ts")
	require.NoError(t, err)
	require.Equal(t, []string{"aac"}, probeCodecs(t, aseg.File))

	_, err = serve(view, "tv", "master.m3u8")
	require.ErrorIs(t, err, playbacksession.ErrSessionEnded, "another viewer")
	_, err = serve(view, "laptop", "720p/index.m3u8")
	require.ErrorIs(t, err, playbacksession.ErrNotFound)

	require.NoError(t, svc.Delete(view.SessionID, "laptop"))
	_, err = serve(view, "laptop", "original/segment-1.ts")
	require.ErrorIs(t, err, playbacksession.ErrSessionEnded)

	// A file the browser plays, while the relay serves another device: repackaged, its ASS and
	// SRT lines sent by the side channel.
	choice, err = svc.Choose(ctx, playbacksession.ChooseRequest{ClientID: "laptop", Link: link("h264-aac.mkv"), Profile: chromeAAC(),
		Network: domain.NetworkLAN, AllowDirect: false})
	require.NoError(t, err)
	require.Equal(t, domain.PathRemux, choice.Decision.Path)
	require.Eventually(t, func() bool { return subs.count() >= 3 }, 20*time.Second, 20*time.Millisecond, "the side channel's events")
	seg, err = serve(choice.Session, "laptop", "original/segment-0.ts")
	require.NoError(t, err)
	require.Equal(t, []string{"h264"}, probeCodecs(t, seg.File))

	// Played as it is when the relay is free; an expired link says so.
	choice, err = svc.Choose(ctx, playbacksession.ChooseRequest{ClientID: "tv", Link: link("h264-aac.mkv"), Profile: chromeAAC(),
		Network: domain.NetworkLAN, AllowDirect: true})
	require.NoError(t, err)
	require.Equal(t, domain.PathDirect, choice.Decision.Path)
	require.Nil(t, choice.Session)
	_, err = svc.Choose(ctx, playbacksession.ChooseRequest{ClientID: "tv", Link: debrid.URL + "/dl/h264-aac.mkv?token=EXPIRED",
		Profile: chromeAAC(), Network: domain.NetworkLAN, AllowDirect: true})
	var coded *playbacksession.Error
	require.ErrorAs(t, err, &coded)
	require.Equal(t, playbacksession.CodeSourceExpired, coded.Code)

	// HEVC 10-bit in Chrome without HEVC: converted (here with libx264, CI's encoder) once the
	// conversion budget gives a slot; the converted original plays as H.264 on 4 s segments.
	conv := budget.New(budget.Config{Status: func() budget.Status { return budget.Status{Ready: true, Encoder: "x264"} }})
	svc2 := playbacksession.New(playbacksession.Options{
		Sources: &Sources{Logger: &logger, Loopback: func() (*loopback.Server, error) { return lb, nil }},
		Transcoder: &Transcoder{Cassette: func() (*cassette.Cassette, error) { return c, nil },
			Encoder: cassette.X264(), BeforeProcess: conv.BeforeProcess},
		Subtitles: &Subtitles{Sink: subs, Logger: &logger},
		Tokens:    tokens,
		Budget:    conv,
	})
	defer svc2.Close()
	choice, err = svc2.Choose(ctx, playbacksession.ChooseRequest{ClientID: "laptop", Link: link("hevc10-opus.mkv"), Profile: chromeAAC(),
		Network: domain.NetworkLAN, AllowDirect: true})
	require.NoError(t, err)
	require.Equal(t, domain.PathFull, choice.Decision.Path)
	require.Equal(t, 1, conv.Running(), "it holds a conversion slot")
	view = choice.Session
	serve2 := func(rest string) (playbacksession.HLSAnswer, error) {
		_, q, _ := strings.Cut(view.PlayURL, "?token=")
		token, _, _ := strings.Cut(q, "&")
		prefix := playbacksession.HLSPrefix + view.SessionID + "/"
		return svc2.Serve(ctx, playbacksession.HLSRequest{SessionID: view.SessionID, ClientID: "laptop", Token: token, Path: prefix + rest, Rest: rest})
	}
	idx, err := serve2("original/index.m3u8")
	require.NoError(t, err)
	require.Contains(t, idx.Playlist, "#EXTINF:4.000000")
	seg, err = serve2("original/segment-1.ts")
	require.NoError(t, err)
	require.Equal(t, []string{"h264"}, probeCodecs(t, seg.File))
	require.NoError(t, svc2.Delete(view.SessionID, "laptop"))
	require.Zero(t, conv.Running(), "the slot is freed with the session")

	// The decision log has one line per decision, and no log line holds the debrid link's token,
	// a session's loopback secret or a playback token.
	text := logs.String()
	require.Equal(t, 3, strings.Count(text, "Chose how this device plays the file"), "svc's decisions (svc2 has no logger)")
	require.Contains(t, text, `"path":"audio"`)
	require.NotContains(t, text, "FAKE-DEBRID-TOKEN")
	require.NotContains(t, text, "k=")
	require.NotContains(t, text, "token=")
}

type logBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *logBuffer) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }
