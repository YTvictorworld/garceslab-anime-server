package cassette

// The repackaging paths with real ffmpeg on the generated test videos (plan #100, step 7):
// every MKV test video whose Cues index the video is served by a fake debrid server, read by
// ffmpeg through the server's loopback source, and repackaged (video copied, audio copied or
// converted to AAC) with segments that start on the keyframes the Cues index.
//
// It runs only with MEDIA_FIXTURES=1 and ffmpeg installed (CI's "Media fixtures" job):
//
//	MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/transcoder/cassette -run TestCopyPaths -v

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/modules/playback/domain"
	"seanime/internal/modules/playback/infrastructure/loopback"
	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	"seanime/internal/util"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// copyEverything is a device profile that opens no file itself and plays HLS with H.264 (any
// profile up to 10-bit), HEVC from MPEG-TS, AAC, AC-3 and E-AC-3: every test video with dense
// Cues gets a copy path, remux for AAC/AC-3/E-AC-3 and audio (converted to AAC) for the rest.
func copyEverything() domain.ClientProfile {
	return domain.ClientProfile{
		Preset: domain.PresetBrowser,
		Video: []domain.VideoSupport{
			{Codec: domain.VideoH264, MaxBitDepth: 10},
			{Codec: domain.VideoHEVC, MaxBitDepth: 10},
		},
		Audio: []domain.AudioSupport{
			{Codec: domain.AudioAAC, MaxChannels: 6},
			{Codec: domain.AudioAC3, MaxChannels: 6},
			{Codec: domain.AudioEAC3, MaxChannels: 8},
		},
		HLS:               domain.HLSMSE,
		CopiesHEVCInTS:    true,
		SelectsAudioTrack: true,
	}
}

func fixturesModuleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, parent, dir, "go.mod not found")
		dir = parent
	}
}

// countingFileServer serves dir with Range support at a link that holds a token, counting the
// bytes it sends.
type countingFileServer struct {
	srv  *httptest.Server
	sent atomic.Int64
}

type countingWriter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (w countingWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	w.n.Add(int64(n))
	return n, err
}

func newCountingFileServer(t *testing.T, dir string) *countingFileServer {
	t.Helper()
	c := &countingFileServer{}
	files := http.FileServer(http.Dir(dir))
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != "FAKE-DEBRID-TOKEN" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		files.ServeHTTP(countingWriter{w, &c.sent}, r)
	}))
	t.Cleanup(c.srv.Close)
	return c
}

type probedPacket struct {
	Size  string `json:"size"`
	Flags string `json:"flags"`
}

func probePackets(t *testing.T, path, stream string) []probedPacket {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", stream,
		"-show_entries", "packet=size,flags", "-of", "json", path).Output()
	require.NoError(t, err, path)
	var p struct {
		Packets []probedPacket `json:"packets"`
	}
	require.NoError(t, json.Unmarshal(out, &p))
	return p.Packets
}

type probedStream struct {
	CodecName string `json:"codec_name"`
	Profile   string `json:"profile"`
	Channels  int    `json:"channels"`
}

func probeStream(t *testing.T, path, stream string) probedStream {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", stream,
		"-show_entries", "stream=codec_name,profile,channels", "-of", "json", path).Output()
	require.NoError(t, err, path)
	var p struct {
		Streams []probedStream `json:"streams"`
	}
	require.NoError(t, json.Unmarshal(out, &p))
	require.NotEmpty(t, p.Streams, path)
	return p.Streams[0]
}

func describeFixture(t *testing.T, path string) domain.Source {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	st, err := f.Stat()
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	md := mkvparser.NewMetadataParser(f, util.NewLogger()).GetMetadata(ctx)
	require.NoError(t, md.Error)
	return domain.DescribeSource(mkvparser.SourceHeader(md, st.Size()))
}

func TestCopyPaths_GeneratedFixtures(t *testing.T) {
	if os.Getenv("MEDIA_FIXTURES") != "1" {
		t.Skip("set MEDIA_FIXTURES=1 to run the repackaging paths with ffmpeg on the test videos")
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	root := fixturesModuleRoot(t)
	dir := t.TempDir()
	out, err := exec.Command(filepath.Join(root, "scripts/fixtures/make-transcode-fixtures.sh"), dir).CombinedOutput()
	require.NoError(t, err, "script output:\n%s", out)

	debrid := newCountingFileServer(t, dir)
	logger := zerolog.Nop()
	lb, err := loopback.New(&logger, loopback.Options{CacheDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = lb.Close() })
	ffmpeg, _ := exec.LookPath("ffmpeg")
	ffprobe, _ := exec.LookPath("ffprobe")
	c, err := New(&NewCassetteOptions{Logger: &logger, HwAccelKind: "cpu", TempOutDir: t.TempDir(),
		FfmpegPath: ffmpeg, FfprobePath: ffprobe})
	require.NoError(t, err)
	t.Cleanup(c.Destroy)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".mkv") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	tested := map[domain.Path]int{}
	for i, name := range names {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name)
			src := describeFixture(t, path)
			for _, a := range src.Audio {
				d, err := domain.DecidePath(src, copyEverything(), domain.Request{AudioTrack: a.Track})
				require.NoError(t, err)
				key := SessionKey(strings.NewReplacer(".", "-").Replace(name)) + SessionKey("-a"+strconv.FormatInt(a.Track, 10))
				switch name {
				case "h264-aac-no-cues.mkv", "h264-aac-sparse-cues.mkv":
					require.Equal(t, domain.PathFull, d.Path, "no usable Cues: no copy path")
					_, err := CopySource(key, "http://127.0.0.1:1/x", src, d)
					require.ErrorIs(t, err, ErrNotACopyPath)
					continue
				case "h264-aac-cut.mkv":
					continue // a cut-off file has no Cues to read at its end
				}
				require.Contains(t, []domain.Path{domain.PathRemux, domain.PathAudio}, d.Path)
				tested[d.Path]++

				link := debrid.srv.URL + "/" + name + "?token=FAKE-DEBRID-TOKEN"
				input, err := lb.Register(string(key), loopback.NewHTTPUpstream(link, nil, nil))
				require.NoError(t, err)
				cs, err := CopySource(key, input, src, d)
				require.NoError(t, err)
				require.Equal(t, ffprobeKeyframes(t, path), roundMillis(cs.Keyframes), "the Cues' keyframes are ffprobe's")
				checkCopySession(t, c, cs, src, d, path, i%2 == 0)
				require.True(t, c.CloseSession(key))
				lb.Unregister(string(key))
			}
		})
	}
	require.Positive(t, tested[domain.PathRemux])
	require.Positive(t, tested[domain.PathAudio])

	// Seeking without downloading the whole file: a new session of a 30 s, 50 MB file asks only
	// for its last segment. (The test videos are too small to tell: the network buffers hold
	// them whole.)
	name := "big.mkv"
	path := filepath.Join(dir, name)
	out, err = exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=24:d=30",
		"-f", "lavfi", "-i", "sine=d=30", "-c:v", "libx264", "-preset", "ultrafast", "-qp", "4", "-g", "48",
		"-keyint_min", "48", "-sc_threshold", "0", "-c:a", "aac", "-shortest", path).CombinedOutput()
	require.NoError(t, err, "%s", out)
	src := describeFixture(t, path)
	d, err := domain.DecidePath(src, copyEverything(), domain.Request{})
	require.NoError(t, err)
	link := debrid.srv.URL + "/" + name + "?token=FAKE-DEBRID-TOKEN"
	input, err := lb.Register("seek-session", loopback.NewHTTPUpstream(link, nil, nil))
	require.NoError(t, err)
	cs, err := CopySource("seek-session", input, src, d)
	require.NoError(t, err)
	before := debrid.sent.Load()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	last := int32(len(cs.Keyframes) - 1)
	_, err = c.SessionVideoSegment(ctx, cs, Original, last, "seek-client")
	require.NoError(t, err)
	st, _ := os.Stat(path)
	read := debrid.sent.Load() - before
	require.Less(t, read, st.Size()/2, "the last segment read %d of %d bytes", read, st.Size())
	t.Logf("last segment of %s: read %d of %d bytes", name, read, st.Size())
}

// checkCopySession plays a copy session's video and its audio and checks them against the source.
func checkCopySession(t *testing.T, c *Cassette, cs Source, src domain.Source, d domain.Decision, path string, fromMiddle bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	master, err := c.SessionMaster(ctx, cs, "client", "")
	require.NoError(t, err)
	require.Contains(t, master, "./original/index.m3u8")
	require.NotContains(t, master, "480p", "a copy session has only the original quality")
	index, err := c.SessionVideoIndex(ctx, cs, Original, "")
	require.NoError(t, err)
	require.Contains(t, index, "#EXT-X-ENDLIST", "the keyframes are known up front")
	n := int32(len(cs.Keyframes))
	require.Equal(t, int(n), strings.Count(index, "segment-"))
	_, err = c.SessionVideoSegment(ctx, cs, P480, 0, "client")
	require.Error(t, err, "no other quality")

	// Every segment, starting from the middle (a seek) or from the start.
	order := make([]int32, 0, n)
	start := int32(0)
	if fromMiddle {
		start = n / 2
	}
	for i := int32(0); i < n; i++ {
		order = append(order, (start+i)%n)
	}
	segs := make([]string, n)
	var mu sync.Mutex
	for _, seg := range order {
		p, err := c.SessionVideoSegment(ctx, cs, Original, seg, "client")
		require.NoError(t, err, "video segment %d", seg)
		mu.Lock()
		segs[seg] = copyOut(t, p)
		mu.Unlock()
	}

	// The video is copied: the same codec and profile, the same packets in the same order, and
	// every segment starts on a keyframe.
	want := probeStream(t, path, "v:0")
	var got []probedPacket
	for seg, p := range segs {
		s := probeStream(t, p, "v:0")
		require.Equal(t, want.CodecName, s.CodecName, "segment %d", seg)
		require.Equal(t, want.Profile, s.Profile, "segment %d", seg)
		packets := probePackets(t, p, "v:0")
		require.NotEmpty(t, packets, "segment %d", seg)
		require.Contains(t, packets[0].Flags, "K", "segment %d starts on a keyframe", seg)
		got = append(got, packets...)
	}
	// The same frames: as many packets, and the same decoded pictures (the packets themselves
	// change a little: MPEG-TS carries H.264/HEVC with start codes and access unit delimiters).
	source := probePackets(t, path, "v:0")
	require.Len(t, got, len(source), "the copied video's packets")
	// Decoded as a player does, one segment after the other (an HEVC open GOP's leading
	// pictures need the previous segment).
	joined := filepath.Join(t.TempDir(), "joined.ts")
	var all []byte
	for _, p := range segs {
		b, err := os.ReadFile(p)
		require.NoError(t, err)
		all = append(all, b...)
	}
	require.NoError(t, os.WriteFile(joined, all, 0o644))
	require.Equal(t, frameHashes(t, path), frameHashes(t, joined), "the copied video's pictures")

	// The audio: copied as it is, or converted to AAC with the decision's channels.
	idx, ok := AudioIndexOf(src, d.Audio.Track)
	require.True(t, ok)
	ap, err := c.SessionAudioSegment(ctx, cs, idx, 0, "client")
	require.NoError(t, err)
	as := probeStream(t, copyOut(t, ap), "a:0")
	if d.Audio.Action == domain.ActionEncode {
		require.Equal(t, "aac", as.CodecName)
		require.Equal(t, d.Audio.Channels, as.Channels)
	} else {
		srcAudio, _ := src.AudioTrack(d.Audio.Track)
		require.Equal(t, string(srcAudio.Codec), as.CodecName)
		require.Equal(t, srcAudio.Channels, as.Channels)
	}
}

// copyOut copies a segment out of the session's folder (it is removed with the session).
func copyOut(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	require.NoError(t, err)
	out := filepath.Join(t.TempDir(), filepath.Base(p))
	require.NoError(t, os.WriteFile(out, b, 0o644))
	return out
}

// frameHashes decodes the first video stream and returns each picture's MD5.
func frameHashes(t *testing.T, path string) []string {
	t.Helper()
	out, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-map", "0:v:0", "-f", "framemd5", "-").Output()
	require.NoError(t, err, path)
	var hashes []string
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ",")
		hashes = append(hashes, strings.TrimSpace(fields[len(fields)-1]))
	}
	return hashes
}

// ffprobeKeyframes are the video's keyframe times by ffprobe, in milliseconds.
func ffprobeKeyframes(t *testing.T, path string) []int64 {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "packet=pts_time,flags", "-of", "csv=print_section=0", path).Output()
	require.NoError(t, err)
	var keys []int64
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Split(line, ",")
		if len(fields) < 2 || !strings.Contains(fields[1], "K") {
			continue
		}
		f, err := strconv.ParseFloat(fields[0], 64)
		require.NoError(t, err)
		keys = append(keys, int64(f*1000+0.5))
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func roundMillis(secs []float64) []int64 {
	out := make([]int64, len(secs))
	for i, s := range secs {
		out[i] = int64(s*1000 + 0.5)
	}
	return out
}
