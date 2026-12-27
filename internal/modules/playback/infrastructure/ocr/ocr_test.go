package ocr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"seanime/internal/testutil/pgsfixture"

	"github.com/stretchr/testify/require"
)

func white(t *testing.T, text string) *image.Paletted {
	t.Helper()
	img, err := pgsfixture.RenderText(text, 44, 3)
	require.NoError(t, err)
	img.Palette = color.Palette{color.RGBA{}, color.RGBA{R: 255, G: 255, B: 255, A: 255}, color.RGBA{A: 255}}
	return img
}

// A bitmap becomes black text on white, cropped to the text, at twice the size with a margin.
func TestPrepare(t *testing.T) {
	src := white(t, "Hello")
	p, err := Prepare(src)
	require.NoError(t, err)
	require.False(t, p.Empty)
	require.False(t, p.UnusualColour, "white text")
	img, err := png.Decode(bytes.NewReader(p.PNG))
	require.NoError(t, err)
	b := img.Bounds()
	require.Greater(t, b.Dx(), 2*margin)
	require.LessOrEqual(t, b.Dx(), src.Bounds().Dx()*scale+2*margin)
	gray, ok := img.(*image.Gray)
	require.True(t, ok)
	blacks := 0
	for _, v := range gray.Pix {
		require.True(t, v == 0 || v == 0xff, "thresholded")
		if v == 0 {
			blacks++
		}
	}
	require.Greater(t, blacks, 100)
	require.Equal(t, uint8(0xff), gray.Pix[0], "a white margin")

	again, err := Prepare(white(t, "Hello"))
	require.NoError(t, err)
	require.Equal(t, p.Hash, again.Hash, "identical bitmaps are recognised once")
	other, err := Prepare(white(t, "World"))
	require.NoError(t, err)
	require.NotEqual(t, p.Hash, other.Hash)

	red := white(t, "Gate 7")
	red.Palette[1] = color.RGBA{R: 230, G: 40, B: 30, A: 255}
	p, err = Prepare(red)
	require.NoError(t, err)
	require.False(t, p.Empty, "red text on black is still text")
	require.True(t, p.UnusualColour, "a red sign")
	yellow := white(t, "Gate 7")
	yellow.Palette[1], yellow.Palette[2] = color.RGBA{R: 250, G: 230, B: 40, A: 255}, color.RGBA{R: 200, G: 30, B: 30, A: 255}
	p, err = Prepare(yellow)
	require.NoError(t, err)
	require.False(t, p.UnusualColour, "yellow text (here on a red outline) is the usual dialogue colour")

	empty := image.NewPaletted(image.Rect(0, 0, 50, 20), color.Palette{color.RGBA{}})
	p, err = Prepare(empty)
	require.NoError(t, err)
	require.True(t, p.Empty)

	_, err = Prepare(image.NewPaletted(image.Rect(0, 0, 4000, 4000), color.Palette{color.RGBA{}}))
	require.ErrorIs(t, err, ErrImageTooLarge, "untrusted sizes are capped before anything is allocated")
}

func fakeTesseract(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "tesseract")
	require.NoError(t, os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755))
	return p
}

// Tesseract runs as `tesseract stdin stdout -l <lang> --psm 6 tsv`, on one thread, with the PNG
// on its stdin, under a time limit; its output is capped.
func TestTesseractRun(t *testing.T) {
	dir := t.TempDir()
	argsFile, envFile, inFile := filepath.Join(dir, "args"), filepath.Join(dir, "env"), filepath.Join(dir, "in")
	tess := &Tesseract{Path: fakeTesseract(t, `echo "$@" > `+argsFile+`
echo "$OMP_THREAD_LIMIT" > `+envFile+`
cat > `+inFile+`
printf 'level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n5\t1\t1\t1\t1\t1\t0\t0\t1\t1\t95\tHi\n'
`)}
	out, err := tess.Recognize(context.Background(), []byte("PNG-BYTES"), "eng")
	require.NoError(t, err)
	require.Contains(t, out, "\tHi")
	args, _ := os.ReadFile(argsFile)
	require.Equal(t, "stdin stdout -l eng --psm 6 tsv", strings.TrimSpace(string(args)))
	env, _ := os.ReadFile(envFile)
	require.Equal(t, "1", strings.TrimSpace(string(env)), "one thread")
	in, _ := os.ReadFile(inFile)
	require.Equal(t, "PNG-BYTES", string(in))

	_, err = tess.Recognize(context.Background(), []byte("x"), "deu")
	require.Error(t, err, "only the image's languages")
	_, err = tess.Recognize(context.Background(), nil, "eng")
	require.Error(t, err)

	slow := &Tesseract{Path: fakeTesseract(t, "sleep 30\n"), Timeout: 200 * time.Millisecond}
	start := time.Now()
	_, err = slow.Recognize(context.Background(), []byte("x"), "eng")
	require.ErrorContains(t, err, "took over")
	require.Less(t, time.Since(start), 5*time.Second, "killed at the time limit")

	loud := &Tesseract{Path: fakeTesseract(t, "head -c 3000000 /dev/zero\n")}
	out, err = loud.Recognize(context.Background(), []byte("x"), "eng")
	require.NoError(t, err)
	require.Equal(t, maxOutputBytes, len(out), "output capped")

	list := &Tesseract{Path: fakeTesseract(t, `echo 'List of available languages in "/x" (2):'; echo eng; echo spa`)}
	require.NoError(t, list.Available(context.Background(), "spa"))
	require.ErrorIs(t, list.Available(context.Background(), "fra"), ErrUnavailable)
	require.ErrorIs(t, (&Tesseract{Path: filepath.Join(dir, "missing")}).Available(context.Background(), "eng"), ErrUnavailable)
}

// The track is read from the cluster where the viewer is: the search finds the next Cluster.
func TestFindCluster(t *testing.T) {
	real := clusterID + "\x88\xE7" // size, then the Timestamp element
	data := make([]byte, 600_000)
	copy(data[300_000:], real)
	copy(data[520_123:], real)
	r := bytes.NewReader(data)
	pos, err := findCluster(r, 10)
	require.NoError(t, err)
	require.EqualValues(t, 300_000, pos)
	pos, err = findCluster(r, 300_001)
	require.NoError(t, err)
	require.EqualValues(t, 520_123, pos)
	_, err = findCluster(r, 520_124)
	require.ErrorIs(t, err, io.EOF)
	// A Cluster ID split across two reads is still found.
	split := make([]byte, 600_000)
	copy(split[256<<10-2:], real)
	pos, err = findCluster(bytes.NewReader(split), 0)
	require.NoError(t, err)
	require.EqualValues(t, 256<<10-2, pos)
}

// The read is paced: a background read beside the viewer's stream.
func TestPacedReader(t *testing.T) {
	r := newPacedReader(context.Background(), bytes.NewReader(make([]byte, 400_000)), 1_000_000)
	start := time.Now()
	n, err := io.Copy(io.Discard, r)
	require.NoError(t, err)
	require.EqualValues(t, 400_000, n)
	require.GreaterOrEqual(t, time.Since(start), 250*time.Millisecond, "400 KB at 1 MB/s")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r = newPacedReader(ctx, bytes.NewReader(make([]byte, 400_000)), 1)
	_, _ = r.Read(make([]byte, 10))
	_, err = r.Read(make([]byte, 10))
	require.ErrorIs(t, err, context.Canceled)
}

// Review LOW 8: the Cluster ID can appear inside other data. A match whose size and first child
// don't look like a cluster's is skipped; one the demuxer can't start at is skipped for the next;
// after that the track is read from the file's start.
func TestClusterFalseMatches(t *testing.T) {
	data := make([]byte, 100_000)
	copy(data[10_000:], clusterID+"\x00\x00")     // no size starts with 0x00
	copy(data[20_000:], clusterID+"\x88\x42")     // not followed by a Timestamp
	copy(data[30_000:], clusterID+"\x88\xE7\x81") // looks like a cluster
	pos, err := findCluster(bytes.NewReader(data), 1)
	require.NoError(t, err)
	require.EqualValues(t, 30_000, pos)

	copy(data[40_000:], clusterID+"\x88\xE7\x81")
	var reads [][2]int64
	err = readTrackFrom(bytes.NewReader(data), 1, func(start, stop int64) error {
		reads = append(reads, [2]int64{start, stop})
		if start == 30_000 {
			return errNotACluster // a false match that doesn't parse
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, [][2]int64{{30_000, -1}, {40_000, -1}, {0, 40_000}}, reads, "the next match, then the part before it")

	reads = nil
	err = readTrackFrom(bytes.NewReader(data), 1, func(start, stop int64) error {
		reads = append(reads, [2]int64{start, stop})
		if start > 0 {
			return errNotACluster
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, [][2]int64{{30_000, -1}, {40_000, -1}, {0, -1}}, reads, "no match parsed: the whole file from its start")

	// Final review: a transport error isn't a false match: the read fails (the job is retried
	// later), nothing else is read.
	reads = nil
	reset := errors.New("connection reset by peer")
	err = readTrackFrom(bytes.NewReader(data), 1, func(start, stop int64) error {
		reads = append(reads, [2]int64{start, stop})
		return fmt.Errorf("ocr: read the file: %w", reset)
	})
	require.ErrorIs(t, err, reset)
	require.Equal(t, [][2]int64{{30_000, -1}}, reads)
}

// failingReader fails with err once it has given n bytes.
type failingReader struct {
	r   *bytes.Reader
	n   int64
	err error
}

func (f *failingReader) Read(b []byte) (int, error) {
	pos, _ := f.r.Seek(0, io.SeekCurrent)
	if pos >= f.n {
		return 0, f.err
	}
	if rest := f.n - pos; int64(len(b)) > rest {
		b = b[:rest]
	}
	return f.r.Read(b)
}

func (f *failingReader) Seek(o int64, w int) (int64, error) { return f.r.Seek(o, w) }

// Final review: what a failure reading from a match means: data that doesn't parse is
// errNotACluster (the next match is tried); the link failing is its own error.
func TestReadFailureAtAMatch(t *testing.T) {
	data := make([]byte, 100_000)
	copy(data[30_000:], clusterID+"\x88\xE7\x81")
	events := 0
	emit := func(ImageEvent) error { return nil }

	err := readTrackRange(context.Background(), bytes.NewReader(data), 3, 30_000, -1, int64(len(data)), &events, emit)
	require.ErrorIs(t, err, errNotACluster, "garbage after the ID")

	reset := errors.New("connection reset by peer")
	err = readTrackRange(context.Background(), &failingReader{r: bytes.NewReader(data), n: 30_002, err: reset}, 3, 30_000, -1, int64(len(data)), &events, emit)
	require.ErrorIs(t, err, reset)
	require.NotErrorIs(t, err, errNotACluster)
}
