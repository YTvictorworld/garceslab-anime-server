package cassette

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Regression (#100, test server): a playback session's ffmpeg converted its whole range (100
// segments) as fast as it could, 6 to 9.5 times playing speed; a Hi10p source took 3 cores and
// drove the CPU past 90 °C. A remote source's head now reads its input at 1.5 times playing speed
// after a 30 s burst, and covers at most three minutes of video; a local file's head (Seanime's
// transcoder) is unchanged.
func TestRemoteSourceHeadsArePaced(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	ffmpeg := writeScript(t, "ffmpeg", `printf '%s\n' "$@" >> '`+argsFile+`'
out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
for s in "$start" $((start + 1)); do f=$(printf "$out" "$s"); : > "$f"; echo "${f##*/}"; done
read -r _ || true`)
	// A 20-minute file with a keyframe every 2 s.
	var kf []float64
	var probe strings.Builder
	probe.WriteString("printf '")
	for i := range 600 {
		kf = append(kf, float64(2*i))
		probe.WriteString(strconv.Itoa(2*i) + ".000000,K__\\n")
	}
	probe.WriteString("'")
	c := newTestCassette(t, ffmpeg, writeScript(t, "ffprobe", probe.String()))

	read := func(src Source, seg int32) []string {
		t.Helper()
		require.NoError(t, os.WriteFile(argsFile, nil, 0o644))
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := c.SessionVideoSegment(ctx, src, P480, seg, "client")
		require.NoError(t, err)
		if !src.Remote {
			waitKeyframesSaved(t, c, src.Hash)
		}
		b, err := os.ReadFile(argsFile)
		require.NoError(t, err)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	value := func(args []string, flag string) string {
		i := indexOf(args, flag)
		if i < 0 || i+1 >= len(args) {
			return ""
		}
		return args[i+1]
	}

	remote := remoteSource("session-paced", "http://127.0.0.1:43999/source/session-paced?k=FAKEsecret")
	remote.Remote = true
	remote.Keyframes = kf
	args := read(remote, 0)
	in := indexOf(args, "-i")
	require.Greater(t, in, 0)
	before := strings.Join(args[:in], " ")
	require.Contains(t, before, "-readrate 1.5 -readrate_initial_burst 30", "the input is read at 1.5x after a 30 s burst")
	require.Equal(t, "182.000000", value(args, "-to"), "the head covers three minutes (segments 0-89), not 100 segments")

	// A head that starts in the middle (a seek, a quality switch) has its own burst and its own
	// three minutes.
	mid := remoteSource("session-paced-mid", "http://127.0.0.1:43999/source/session-paced-mid?k=FAKEsecret")
	mid.Remote = true
	mid.Keyframes = kf
	args = read(mid, 300)
	require.Contains(t, strings.Join(args[:indexOf(args, "-i")], " "), "-readrate_initial_burst 30")
	ss, err := strconv.ParseFloat(value(args, "-ss"), 64)
	require.NoError(t, err)
	to, err := strconv.ParseFloat(value(args, "-to"), 64)
	require.NoError(t, err)
	require.InDelta(t, 600, ss, 2)
	require.LessOrEqual(t, to-ss, float64(pacedHeadSeconds)+4)

	local := read(FileSource("/media/local.mkv", "localhash-paced", charMediaInfos()[0].info), 0)
	joined := strings.Join(local, " ")
	require.NotContains(t, joined, "-readrate")
	to, err = strconv.ParseFloat(value(local, "-to"), 64)
	require.NoError(t, err)
	require.Greater(t, to, float64(190), "a local file's head keeps its 100 segments (less two while the keyframes still arrive)")
}

// pacedEnd: at most pacedHeadSeconds of video, at least one segment, only for a remote source.
func TestPacedEnd(t *testing.T) {
	var kf []float64
	for i := range 200 {
		kf = append(kf, float64(4*i)) // a converted session's fixed 4 s segments
	}
	s := &Session{Remote: true, Keyframes: completeKeyframeIndex("h", kf)}
	p := &Pipeline{session: s}
	require.Equal(t, int32(45), p.pacedEnd(0, 100), "45 segments of 4 s")
	require.Equal(t, int32(55), p.pacedEnd(10, 100))
	require.Equal(t, int32(30), p.pacedEnd(10, 30), "a shorter range stays as it is")
	require.Equal(t, int32(11), p.pacedEnd(10, 11))
	s.Remote = false
	require.Equal(t, int32(100), p.pacedEnd(0, 100))
	require.Equal(t, []string(nil), pacedInputArgs(false))
}

// Review of the pacing (#376, HIGH): a request about 40 s ahead of a running paced head (the
// viewer skips the opening) used to wait for that head, which advances at 1.5 times playing
// speed: about 30 s, past the request's deadline. It now gets a new head with its own burst.
func TestForwardSkipWithinAPacedHeadGetsANewHead(t *testing.T) {
	starts := filepath.Join(t.TempDir(), "starts")
	// A head lists its first two segments, then is slow (paced) until told to quit.
	ffmpeg := writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
echo "$start" >> '`+starts+`'
for s in "$start" $((start + 1)); do f=$(printf "$out" "$s"); : > "$f"; echo "${f##*/}"; done
read -r _ || true`)
	c := newTestCassette(t, ffmpeg, writeScript(t, "ffprobe", sixKeyframes))
	var kf []float64
	for i := range 600 {
		kf = append(kf, float64(2*i))
	}
	src := remoteSource("session-skip", "http://127.0.0.1:43999/source/session-skip?k=FAKEsecret")
	src.Remote = true
	src.Keyframes = kf

	get := func(seg int32) error {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, err := c.SessionVideoSegment(ctx, src, P480, seg, "client")
		return err
	}
	require.NoError(t, get(0))
	require.NoError(t, get(1))
	// Segment 21 is 42 s ahead of the head (at segment 1), inside its three minutes.
	start := time.Now()
	require.NoError(t, get(21), "served by a new head, not by waiting for the paced one")
	require.Less(t, time.Since(start), 2*time.Second)
	b, err := os.ReadFile(starts)
	require.NoError(t, err)
	require.Contains(t, strings.Fields(string(b)), "20", "a head started at the skip (its pre-segment 20)")

	// The next segment in order waits for that head (one segment ahead of it): no other head
	// starts (the fake head never lists it, so the wait ends with the request).
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err = c.SessionVideoSegment(ctx, src, P480, 22, "client")
	require.Error(t, err)
	b, err = os.ReadFile(starts)
	require.NoError(t, err)
	require.Equal(t, []string{"0", "20"}, strings.Fields(string(b)))
}

func TestPacedTooFar(t *testing.T) {
	p := &Pipeline{session: &Session{Remote: true}}
	require.False(t, p.pacedTooFar(4), "the next segment waits")
	require.False(t, p.pacedTooFar(pacedSpawnDistance))
	require.True(t, p.pacedTooFar(45))
	p.session.Remote = false
	require.False(t, p.pacedTooFar(45), "a local file's heads aren't paced")
}
