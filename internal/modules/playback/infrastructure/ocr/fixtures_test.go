package ocr

// OCR of the generated test video's image subtitles with the real Tesseract (plan #100 §13: OCR
// accuracy on the fixture, sign skipping). It runs only with MEDIA_FIXTURES=1, ffmpeg and
// tesseract (with English) installed (CI's "Media fixtures" job):
//
//	MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/ocr -run TestFixture -v

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"seanime/internal/modules/playback/application/ocrtracks"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/testutil/pgsfixture"

	"github.com/stretchr/testify/require"
)

// makePGSFixture writes h264-aac-pgs.mkv as the fixture script makes it: 1280×720, 6 s, a
// dialogue PGS track (track 3) and a sign-like one (track 4).
func makePGSFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, sets func() ([]pgsfixture.DisplaySet, error)) string {
		s, err := sets()
		require.NoError(t, err)
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		require.NoError(t, err)
		require.NoError(t, pgsfixture.Write(f, pgsfixture.VideoWidth, pgsfixture.VideoHeight, s))
		require.NoError(t, f.Close())
		return p
	}
	dialogue := write("dialogue.sup", pgsfixture.DialogueSets)
	signs := write("signs.sup", pgsfixture.SignSets)
	out := filepath.Join(dir, "h264-aac-pgs.mkv")
	// -copyts keeps the subtitles' own times (ffmpeg would start each input at 0).
	cmd := exec.Command("ffmpeg", "-y", "-v", "error", "-copyts",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=24:duration=6",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=6",
		"-i", dialogue, "-i", signs,
		"-map", "0:v", "-map", "1:a", "-map", "2:s", "-map", "3:s",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-c:s", "copy",
		"-metadata:s:s:0", "language=eng", "-metadata:s:s:0", "title=Dialogue",
		"-metadata:s:s:1", "language=eng", "-metadata:s:s:1", "title=Signs",
		out)
	b, err := cmd.CombinedOutput()
	require.NoError(t, err, "ffmpeg: %s", b)
	return out
}

func recogniseTrack(t *testing.T, path string, track uint8) ([]domain.OCRCue, ocrtracks.Stats, time.Duration) {
	t.Helper()
	rec := &Recognizer{Engine: &Tesseract{}, BytesPerSecond: 1 << 30}
	var cues []domain.OCRCue
	var stats ocrtracks.Stats
	start := time.Now()
	err := rec.Run(context.Background(), ocrtracks.Job{Lang: "eng", Input: Input{Track: track,
		Open: func() (io.ReadSeekCloser, error) { return os.Open(path) }}},
		func(context.Context) error { return nil },
		func(c []domain.OCRCue, s ocrtracks.Stats) { cues, stats = append([]domain.OCRCue(nil), c...), s })
	require.NoError(t, err)
	return cues, stats, time.Since(start)
}

// similarity is 1 − the Levenshtein distance over the longer length.
func similarity(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 && len(rb) == 0 {
		return 1
	}
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return 1 - float64(prev[len(rb)])/float64(max(len(ra), len(rb)))
}

func TestFixture_OCRReadsTheDialogueAndSkipsTheSigns(t *testing.T) {
	if os.Getenv("MEDIA_FIXTURES") != "1" {
		t.Skip("set MEDIA_FIXTURES=1 to run the OCR on a generated file")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	if err := (&Tesseract{}).Available(context.Background(), "eng"); err != nil {
		t.Skip("tesseract with English is not installed")
	}
	path := makePGSFixture(t)

	cues, stats, took := recogniseTrack(t, path, 3)
	require.Len(t, cues, len(pgsfixture.DialogueLines), "both dialogue lines kept: %+v", cues)
	total := 0.0
	exact := 0
	for i, want := range pgsfixture.DialogueLines {
		got := strings.ReplaceAll(cues[i].Text, "\n", " ")
		sim := similarity(want.Text, got)
		total += sim
		if got == want.Text {
			exact++
		}
		t.Logf("line %d: %q (similarity %.3f)", i+1, got, sim)
		require.InDelta(t, want.Start.Seconds(), cues[i].Start.Seconds(), 0.05, "line %d start", i+1)
		require.InDelta(t, want.End.Seconds(), cues[i].End.Seconds(), 0.05, "line %d end", i+1)
		require.False(t, cues[i].Top, "dialogue at the bottom")
	}
	accuracy := total / float64(len(pgsfixture.DialogueLines))
	t.Logf("dialogue: %d/%d lines exact, character accuracy %.1f%%, %d dropped, %d skipped, %s",
		exact, len(cues), accuracy*100, stats.Dropped, stats.Skipped, took.Round(time.Millisecond))
	require.GreaterOrEqual(t, accuracy, 0.95, "clean dialogue reads almost perfectly")
	require.Zero(t, stats.Skipped)

	// Read from where the viewer is (here: past the first line), then the part before: every
	// line still comes, the later one first.
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	info, err := f.Stat()
	require.NoError(t, err)
	var starts []time.Duration
	require.NoError(t, ReadTrack(context.Background(), f, 3, info.Size()*3/5, func(ev ImageEvent) error {
		starts = append(starts, ev.Start)
		return nil
	}))
	require.ElementsMatch(t, []time.Duration{pgsfixture.DialogueLines[0].Start, pgsfixture.DialogueLines[1].Start}, starts)

	cues, stats, _ = recogniseTrack(t, path, 4)
	require.Empty(t, cues, "the signs (two slanted coloured objects at the top) are skipped, not shown wrong")
	require.GreaterOrEqual(t, stats.Skipped, 1)
	t.Logf("signs: %d skipped", stats.Skipped)
}

// cutReader is a file whose data ends early (the service closed the connection partway) and says
// so with io.EOF, as some readers do, while its size is the whole file's.
type cutReader struct {
	f   *os.File
	at  int64
	pos int64
}

func (c *cutReader) Read(b []byte) (int, error) {
	if c.pos >= c.at {
		return 0, io.EOF
	}
	if rest := c.at - c.pos; int64(len(b)) > rest {
		b = b[:rest]
	}
	n, err := c.f.ReadAt(b, c.pos)
	c.pos += int64(n)
	if errors.Is(err, io.EOF) && n > 0 {
		err = nil
	}
	return n, err
}

func (c *cutReader) Seek(off int64, whence int) (int64, error) {
	info, err := c.f.Stat()
	if err != nil {
		return 0, err
	}
	switch whence {
	case io.SeekStart:
		c.pos = off
	case io.SeekCurrent:
		c.pos += off
	case io.SeekEnd:
		c.pos = info.Size() + off
	}
	return c.pos, nil
}

// Test-server run (#100): the debrid CDN refused connections partway, the read ended at about a
// tenth of the file, and the OCR took that for the track's end: a "ready" track with nothing in
// it. A read that ends before the file does is now an error; the whole file still reads.
func TestReadTrackCutShortIsAnError(t *testing.T) {
	if os.Getenv("MEDIA_FIXTURES") != "1" {
		t.Skip("set MEDIA_FIXTURES=1 to read a generated file")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	path := makePGSFixture(t)
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	info, err := f.Stat()
	require.NoError(t, err)

	n := 0
	require.NoError(t, ReadTrack(context.Background(), &cutReader{f: f, at: info.Size()}, 3, 0, func(ImageEvent) error { n++; return nil }))
	require.Equal(t, len(pgsfixture.DialogueLines), n, "the whole file reads to the end")

	err = ReadTrack(context.Background(), &cutReader{f: f, at: info.Size() / 10}, 3, 0, func(ImageEvent) error { return nil })
	require.ErrorIs(t, err, ErrReadEndedEarly)
}
