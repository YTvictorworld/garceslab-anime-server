package mkvparser

// Checks the generated test videos (scripts/fixtures/make-transcode-fixtures.sh): each file is
// what its name says, as ffprobe and this parser read it. It also keeps the web's copy of what the
// server sends the browser for each file (the "watch" event's Matroska header), which the
// browser's "can this browser play it?" check is tested against
// (seanime-web/src/app/(main)/_features/native-player/browser-playback.test.ts).
//
// It runs only with MEDIA_FIXTURES=1 and ffmpeg installed (CI's "Media fixtures" job):
//
//	MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/matroska -run TestGeneratedFixtures -v
//
// Rewrite the web's copy only on purpose (after changing the script):
//
//	MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/matroska -run TestGeneratedFixtures -update-web-fixtures

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/util"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var updateWebFixtures = flag.Bool("update-web-fixtures", false, "rewrite the web's copy of the generated fixtures' headers")

// webFixturesPath is the web's copy, relative to the module root.
const webFixturesPath = "seanime-web/src/app/(main)/_features/native-player/__fixtures__/release-headers.json"

// expectedFixture is what a generated file must contain.
type expectedFixture struct {
	videoCodec   string // ffprobe codec_name
	videoProfile string // ffprobe profile
	pixFmt       string
	audio        []string // codec_name:channels, in order
	subtitles    []string // ffprobe codec_name, in order
	attachments  int
	// What this parser must find: the video track's Matroska codec id, whether the file has a
	// seek index (Cues), and the largest gap between two cues (0: don't check).
	codecID   string
	cues      bool
	minCueGap time.Duration
	mp4       bool
	cut       bool
}

var generatedFixtures = map[string]expectedFixture{
	"h264-aac.mkv": {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"aac:2"},
		subtitles: []string{"ass", "subrip"}, attachments: 1, codecID: "V_MPEG4/ISO/AVC", cues: true},
	"h264-aac.mp4": {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"aac:2"}, mp4: true},
	"h264-dual-audio.mkv": {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"aac:2", "ac3:6"},
		codecID: "V_MPEG4/ISO/AVC", cues: true},
	"h264-dts-then-aac.mkv": {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"dts:6", "aac:2"},
		codecID: "V_MPEG4/ISO/AVC", cues: true},
	"hi10p-flac51.mkv": {videoCodec: "h264", videoProfile: "High 10", pixFmt: "yuv420p10le", audio: []string{"flac:6"},
		codecID: "V_MPEG4/ISO/AVC", cues: true},
	"hevc10-opus.mkv": {videoCodec: "hevc", videoProfile: "Main 10", pixFmt: "yuv420p10le", audio: []string{"opus:2"},
		codecID: "V_MPEGH/ISO/HEVC", cues: true},
	"h264-ac3.mkv":    {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"ac3:6"}, codecID: "V_MPEG4/ISO/AVC", cues: true},
	"h264-eac3.mkv":   {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"eac3:6"}, codecID: "V_MPEG4/ISO/AVC", cues: true},
	"h264-dts.mkv":    {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"dts:6"}, codecID: "V_MPEG4/ISO/AVC", cues: true},
	"h264-truehd.mkv": {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"truehd:6"}, codecID: "V_MPEG4/ISO/AVC", cues: true},
	"h264-flac51.mkv": {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"flac:6"}, codecID: "V_MPEG4/ISO/AVC", cues: true},
	"h264-aac-pgs.mkv": {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"aac:2"},
		subtitles: []string{"hdmv_pgs_subtitle", "hdmv_pgs_subtitle"}, codecID: "V_MPEG4/ISO/AVC", cues: true},
	"h264-aac-no-cues.mkv": {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"aac:2"},
		codecID: "V_MPEG4/ISO/AVC", cues: false},
	"h264-aac-sparse-cues.mkv": {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"aac:2"},
		codecID: "V_MPEG4/ISO/AVC", cues: true, minCueGap: 19 * time.Second},
	"h264-aac-cut.mkv": {videoCodec: "h264", videoProfile: "High", pixFmt: "yuv420p", audio: []string{"aac:2"},
		subtitles: []string{"ass", "subrip"}, attachments: 1, codecID: "V_MPEG4/ISO/AVC", cut: true},
}

// ffprobeProfiles maps ffprobe's video profile names to the source description's.
var ffprobeProfiles = map[string]domain.VideoProfile{
	"High":    domain.ProfileH264High,
	"High 10": domain.ProfileH264High10,
	"Main 10": domain.ProfileHEVCMain10,
}

// webFixture is one entry of the web's copy: the parts of the "watch" event the browser's check
// reads, exactly as the server encodes them.
type webFixture struct {
	MimeType    string          `json:"mimeType"`
	MkvMetadata json.RawMessage `json:"mkvMetadata,omitempty"`
}

type ffprobeOut struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		CodecName string `json:"codec_name"`
		Profile   string `json:"profile"`
		PixFmt    string `json:"pix_fmt"`
		Channels  int    `json:"channels"`
	} `json:"streams"`
}

func TestGeneratedFixtures(t *testing.T) {
	if os.Getenv("MEDIA_FIXTURES") != "1" {
		t.Skip("set MEDIA_FIXTURES=1 to generate and check the test videos (needs ffmpeg)")
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	root := moduleRoot(t)
	dir := t.TempDir()
	cmd := exec.Command(filepath.Join(root, "scripts/fixtures/make-transcode-fixtures.sh"), dir)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "script output:\n%s", out)

	names := make([]string, 0, len(generatedFixtures))
	for name := range generatedFixtures {
		names = append(names, name)
	}
	sort.Strings(names)
	web := map[string]webFixture{}

	for _, name := range names {
		want := generatedFixtures[name]
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name)
			probe := ffprobe(t, path)
			var audio, subs []string
			attachments := 0
			videoSeen := false
			for _, s := range probe.Streams {
				switch s.CodecType {
				case "video":
					if videoSeen {
						continue // MP4 cover art and the like
					}
					videoSeen = true
					require.Equal(t, want.videoCodec, s.CodecName)
					require.Equal(t, want.videoProfile, s.Profile)
					require.Equal(t, want.pixFmt, s.PixFmt)
				case "audio":
					audio = append(audio, s.CodecName+":"+itoa(s.Channels))
				case "subtitle":
					subs = append(subs, s.CodecName)
				case "attachment":
					attachments++
				}
			}
			require.True(t, videoSeen, "a video stream")
			require.Equal(t, want.audio, audio)
			require.Equal(t, want.subtitles, subs)
			require.Equal(t, want.attachments, attachments)

			if want.mp4 {
				web[name] = webFixture{MimeType: "video/mp4"}
				return
			}

			f, err := os.Open(path)
			require.NoError(t, err)
			defer f.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			md := NewMetadataParser(f, util.NewLogger()).GetMetadata(ctx)
			require.NoError(t, md.Error)
			require.NotEmpty(t, md.VideoTracks)
			require.Equal(t, want.codecID, md.VideoTracks[0].CodecID)
			require.Len(t, md.AudioTracks, len(want.audio))
			if !want.cut {
				require.Equal(t, want.cues, len(md.Cues) > 0, "cues: %d", len(md.Cues))
			}
			if want.cues && !want.cut {
				// Cue times are in nanoseconds. Every fixture has a keyframe every 2 s, except
				// the sparse one.
				var gap time.Duration
				for i := 1; i < len(md.Cues); i++ {
					gap = max(gap, time.Duration(md.Cues[i].Time-md.Cues[i-1].Time))
				}
				if want.minCueGap > 0 {
					require.GreaterOrEqual(t, gap, want.minCueGap)
				} else {
					require.LessOrEqual(t, gap, 3*time.Second)
				}
			}

			// The source description the playback decision reads (plan #100, §3.2): the
			// profile and bit depth from CodecPrivate agree with ffprobe, and the seek index
			// is usable for copying the video exactly when the Cues are dense.
			st, err := f.Stat()
			require.NoError(t, err)
			src := domain.DescribeSource(SourceHeader(md, st.Size()))
			require.NotNil(t, src.Video)
			require.Equal(t, ffprobeProfiles[want.videoProfile], src.Video.Profile, "ffprobe profile %q", want.videoProfile)
			wantDepth := 8
			if strings.Contains(want.pixFmt, "10le") {
				wantDepth = 10
			}
			require.Equal(t, wantDepth, src.Video.BitDepth, "pixel format %s", want.pixFmt)
			require.Len(t, src.Audio, len(want.audio))
			require.Len(t, src.Subtitles, len(want.subtitles))
			if !want.cut {
				require.Equal(t, want.cues && want.minCueGap == 0, src.Seek.VideoKeyframes,
					"longest gap between video cues: %s", src.Seek.LongestVideoGap)
			}

			// The web's copy: the header as the "watch" event encodes it, with the subtitle
			// tracks' long headers (ASS styles) left out to keep the file small.
			for _, tr := range md.Tracks {
				if tr.Type != TrackTypeVideo {
					tr.CodecPrivate = ""
				}
			}
			b, err := json.Marshal(md)
			require.NoError(t, err)
			web[name] = webFixture{MimeType: "video/x-matroska", MkvMetadata: b}
		})
	}

	webPath := filepath.Join(root, webFixturesPath)
	if *updateWebFixtures {
		b, err := json.MarshalIndent(web, "", "  ")
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Dir(webPath), 0o755))
		require.NoError(t, os.WriteFile(webPath, append(b, '\n'), 0o644))
		return
	}

	// The web's copy must describe the same files: same codecs, video profile bytes and channels
	// (the bytes of the video's codec data after the profile can differ between ffmpeg builds).
	raw, err := os.ReadFile(webPath)
	require.NoError(t, err, "run with -update-web-fixtures to create %s", webFixturesPath)
	var committed map[string]webFixture
	require.NoError(t, json.Unmarshal(raw, &committed))
	require.Equal(t, sortedKeys(web), sortedKeys(committed))
	for name, got := range web {
		require.Equal(t, summarize(t, got), summarize(t, committed[name]), name)
	}
}

// summarize reduces a web fixture to what must not change: the mime type, each track's type,
// codec, channels and default flag, and the video codec data's first four bytes (profile, level).
func summarize(t *testing.T, f webFixture) string {
	t.Helper()
	if len(f.MkvMetadata) == 0 {
		return f.MimeType
	}
	var md struct {
		Tracks []struct {
			Type         string `json:"type"`
			CodecID      string `json:"codecID"`
			Default      bool   `json:"default"`
			CodecPrivate string `json:"codecPrivate"`
			Audio        *struct {
				Channels int `json:"Channels"`
			} `json:"audio"`
		} `json:"tracks"`
	}
	require.NoError(t, json.Unmarshal(f.MkvMetadata, &md))
	var buf bytes.Buffer
	buf.WriteString(f.MimeType)
	for _, tr := range md.Tracks {
		buf.WriteString("|" + tr.Type + ":" + tr.CodecID)
		if tr.Default {
			buf.WriteString(":default")
		}
		if tr.Audio != nil {
			buf.WriteString(":" + itoa(tr.Audio.Channels) + "ch")
		}
		if tr.Type == "video" {
			p := []rune(tr.CodecPrivate)
			buf.WriteString(":" + string(p[:min(4, len(p))]))
		}
	}
	return buf.String()
}

func ffprobe(t *testing.T, path string) ffprobeOut {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-show_streams", "-of", "json", path).Output()
	require.NoError(t, err)
	var p ffprobeOut
	require.NoError(t, json.Unmarshal(out, &p))
	return p
}

func sortedKeys(m map[string]webFixture) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func itoa(n int) string { return strconv.Itoa(n) }
