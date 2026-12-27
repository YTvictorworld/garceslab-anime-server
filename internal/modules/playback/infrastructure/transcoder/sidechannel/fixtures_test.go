package sidechannel

// The side channel on a real file (plan #100, step 9): a 60-second Matroska file with an SRT, an
// ASS and a PGS track (made here with ffmpeg and pgsfixture), served by a fake debrid server and
// read through the server's loopback source. The events it sends equal the ones the Matroska
// parser reads from the file itself, from the start and after a seek (where reading starts at a
// cue's cluster, not at the file's start).
//
// It runs only with MEDIA_FIXTURES=1 and ffmpeg installed (CI's "Media fixtures" job):
//
//	MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/transcoder/sidechannel -run TestFixture -v

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	matroska "seanime/internal/modules/playback/contracts/matroska"
	"seanime/internal/modules/playback/infrastructure/loopback"
	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	"seanime/internal/testutil/pgsfixture"
	httputil "seanime/internal/util/http"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const fixtureSeconds = 60

func srtTime(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func assTime(d time.Duration) string {
	cs := d.Milliseconds() / 10
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}

// makeLongFixture writes a 60 s file with a keyframe (and a cue) every 2 s and three subtitle
// tracks: SRT and ASS every 3 s, PGS every 6 s (one object, or two at once every other time).
func makeLongFixture(t *testing.T, dir string) string {
	t.Helper()
	var srt, ass strings.Builder
	ass.WriteString("[Script Info]\nScriptType: v4.00+\nPlayResX: 320\nPlayResY: 240\n\n[V4+ Styles]\n" +
		"Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n" +
		"Style: Default,Arial,20,&H00FFFFFF,&H000000FF,&H00000000,&H80000000,0,0,0,0,100,100,0,0,1,2,0,2,10,10,10,1\n\n" +
		"[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	n := 0
	for s := 1 * time.Second; s < fixtureSeconds*time.Second-2*time.Second; s += 3 * time.Second {
		n++
		fmt.Fprintf(&srt, "%d\n%s --> %s\nText line %d, with a comma\n\n", n, srtTime(s), srtTime(s+2*time.Second), n)
		fmt.Fprintf(&ass, "Dialogue: 0,%s,%s,Default,,0,0,0,,{\\i1}ASS line %d{\\i0}, two, commas\n", assTime(s), assTime(s+2*time.Second), n)
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "subs.srt"), []byte(srt.String()), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "subs.ass"), []byte(ass.String()), 0o644))

	var sets []pgsfixture.DisplaySet
	palette := []pgsfixture.Color{pgsfixture.Transparent, pgsfixture.White, pgsfixture.Black}
	for i, s := 0, 2*time.Second; s < fixtureSeconds*time.Second-3*time.Second; i, s = i+1, s+6*time.Second {
		line, err := pgsfixture.RenderText(fmt.Sprintf("Image line %d", i), 18, 2)
		require.NoError(t, err)
		objects := []pgsfixture.Object{{X: 20, Y: 200, Bitmap: line}}
		if i%2 == 1 {
			sign, err := pgsfixture.RenderText(fmt.Sprintf("Sign %d", i), 14, 1)
			require.NoError(t, err)
			objects = append(objects, pgsfixture.Object{X: 20, Y: 10, Bitmap: sign})
		}
		sets = append(sets, pgsfixture.DisplaySet{Start: s, End: s + 2*time.Second, Palette: palette, Objects: objects})
	}
	sup, err := os.Create(filepath.Join(dir, "subs.sup"))
	require.NoError(t, err)
	require.NoError(t, pgsfixture.Write(sup, 320, 240, sets))
	require.NoError(t, sup.Close())

	out := filepath.Join(dir, "long.mkv")
	cmd := exec.Command("ffmpeg", "-y", "-v", "error",
		"-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=320x240:rate=24:duration=%d", fixtureSeconds),
		"-i", filepath.Join(dir, "subs.srt"), "-i", filepath.Join(dir, "subs.ass"), "-i", filepath.Join(dir, "subs.sup"),
		"-map", "0:v", "-map", "1:s", "-map", "2:s", "-map", "3:s",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-keyint_min", "48", "-sc_threshold", "0",
		"-c:s:0", "srt", "-c:s:1", "ass", "-c:s:2", "copy",
		out)
	b, err := cmd.CombinedOutput()
	require.NoError(t, err, "ffmpeg: %s", b)
	return out
}

// collect reads every event of a parser's stream.
func collect(t *testing.T, parser *mkvparser.MetadataParser, r io.ReadSeekCloser) []*matroska.SubtitleEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	events, errs, _ := parser.ExtractSubtitles(ctx, r, 0, 0, 0)
	var out []*matroska.SubtitleEvent
	for events != nil || errs != nil {
		select {
		case e, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			out = append(out, e)
		case err, ok := <-errs:
			if !ok {
				errs = nil
				continue
			}
			require.NoError(t, err)
		case <-ctx.Done():
			t.Fatal("reading the file's subtitles took too long")
		}
	}
	return out
}

func keys(events []*matroska.SubtitleEvent) []string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = mkvparser.GetSubtitleEventKey(e)
	}
	return out
}

func TestFixture_EventsEqualTheSourcesFromTheStartAndAfterASeek(t *testing.T) {
	if os.Getenv("MEDIA_FIXTURES") != "1" {
		t.Skip("set MEDIA_FIXTURES=1 to run the subtitle side channel on a generated file")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	dir := t.TempDir()
	path := makeLongFixture(t, dir)
	logger := zerolog.Nop()

	// What the parser reads from the file itself.
	local, err := os.Open(path)
	require.NoError(t, err)
	defer local.Close()
	stream, err := os.Open(path)
	require.NoError(t, err)
	reference := collect(t, mkvparser.NewMetadataParser(local, &logger), stream)
	codecs := map[string]int{}
	images := 0
	for _, e := range reference {
		codecs[e.CodecID]++
		if e.ExtraData["type"] == "image" {
			images++
			require.True(t, strings.HasPrefix(e.Text, "data:image/png;base64,"))
		}
	}
	require.Greater(t, codecs["S_TEXT/ASS"], 30, "the SRT (sent as ASS) and ASS lines")
	require.GreaterOrEqual(t, images, 9, "the PGS lines")

	// The same file behind a debrid link, read through the loopback source.
	debrid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != "FAKE-DEBRID-TOKEN" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, path)
	}))
	defer debrid.Close()
	lb, err := loopback.New(&logger, loopback.Options{CacheDir: t.TempDir()})
	require.NoError(t, err)
	defer lb.Close()
	src, err := lb.Register("session-subs", loopback.NewHTTPUpstream(debrid.URL+"/long.mkv?token=FAKE-DEBRID-TOKEN", nil, nil))
	require.NoError(t, err)
	open := func() (io.ReadSeekCloser, error) { return httputil.NewLazyHttpReadSeekerFromURLWithHeaders(src, nil) }
	header, err := open()
	require.NoError(t, err)
	defer header.Close()
	parser := mkvparser.NewMetadataParser(header, &logger)
	info, err := os.Stat(path)
	require.NoError(t, err)

	sink := &recordingSink{}
	ch := New(Options{ClientID: "client-1", PlaybackID: "playback-1", Parser: parser, Open: open, Sink: sink,
		FileSize: info.Size(), Logger: &logger})
	defer ch.Close()

	eventsOf := func(gen int64) []*matroska.SubtitleEvent {
		var out []*matroska.SubtitleEvent
		for _, b := range sink.all() {
			if b.gen == gen {
				out = append(out, b.events...)
			}
		}
		return out
	}
	waitFor := func(gen int64, want []*matroska.SubtitleEvent) {
		t.Helper()
		require.Eventually(t, func() bool { return len(eventsOf(gen)) >= len(want) }, 30*time.Second, 10*time.Millisecond)
		time.Sleep(200 * time.Millisecond) // nothing more comes
		require.Equal(t, keys(want), keys(eventsOf(gen)))
	}

	g1 := ch.Seek(0)
	waitFor(g1, reference)

	// After a seek to 50 s the reading starts at the cue 30 s earlier (an image track's
	// preroll), not at the file's start, and every event still on screen at 50 s or later is
	// sent again, as the file has it.
	const seek = 50.0
	offset, backoff := StartOffset(parser.GetMetadata(context.Background()), info.Size(), seek)
	require.Greater(t, offset, int64(0))
	require.Zero(t, backoff)
	var after []*matroska.SubtitleEvent
	for _, e := range reference {
		if e.StartTime+e.Duration >= seek*1000 {
			after = append(after, e)
		}
	}
	require.NotEmpty(t, after)
	require.Less(t, len(after), len(reference))
	t.Logf("%d events in the file (%d images); %d still on screen at %.0f s, read from byte %d of %d",
		len(reference), images, len(after), seek, offset, info.Size())
	g2 := ch.Seek(seek)
	waitFor(g2, after)

	// Back to the start: everything again.
	g3 := ch.Seek(0)
	waitFor(g3, reference)
}
