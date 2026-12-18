package cassette

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// segmentFfmpeg writes a fake ffmpeg that, like the real one, writes the first two segments of
// its range (from -segment_start_number) to the output pattern (its last argument) and lists them
// on stdout, then keeps running until it is told to quit ("q" on stdin) or killed.
func segmentFfmpeg(t *testing.T) string {
	t.Helper()
	return writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
for i in $start $((start+1)); do
	f=$(printf "$out" "$i"); : > "$f"; echo "${f##*/}"
done
read -r _ || true`)
}

// pipelineOf returns the session's pipeline for the request kind (nil if there is none).
func pipelineOf(s *Session, audio bool) *Pipeline {
	if audio {
		s.audiosMu.Lock()
		defer s.audiosMu.Unlock()
		return s.audios[0]
	}
	s.videosMu.Lock()
	defer s.videosMu.Unlock()
	return s.videos[P480]
}

// Regression test (#249): when a client switched from file A to file B, the tracker stopped A's
// session (its ffmpeg) but kept its stopped pipelines. Going back to A before the session was
// destroyed (4 h later) reused them, and a segment that wasn't encoded yet failed ("governor
// denied slot": the pipeline's context was cancelled for good). Segments of A must work again.
func TestGoingBackToAFileServesItsSegmentsAgain(t *testing.T) {
	for name, audio := range map[string]bool{"video": false, "audio": true} {
		t.Run(name, func(t *testing.T) {
			ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n10.000000,K__\n'`)
			c := newTestCassette(t, segmentFfmpeg(t), ffprobe)
			info := charMediaInfos()[0].info
			const fileA, fileB = "/media/episode-a.mkv", "/media/episode-b.mkv"
			segment := func(seg int32) error {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				var err error
				if audio {
					_, err = c.GetAudioSegment(ctx, fileA, "hash-a", info, 0, seg, "client")
				} else {
					_, err = c.GetVideoSegment(ctx, fileA, "hash-a", info, P480, seg, "client")
				}
				return err
			}

			// The client plays A: its first segments are encoded.
			require.NoError(t, segment(0))
			waitKeyframesSaved(t, c, "hash-a")
			sessionA := c.getSessionByPath(fileA)
			require.NotNil(t, sessionA)
			stopped := pipelineOf(sessionA, audio)
			require.NotNil(t, stopped)

			// It switches to B: the tracker stops A's session.
			_, err := c.GetMaster(context.Background(), fileB, "hash-b", info, "client", "token")
			require.NoError(t, err)
			waitKeyframesSaved(t, c, "hash-b")
			require.Eventually(t, func() bool { return stopped.ctx.Err() != nil }, 5*time.Second, time.Millisecond,
				"the tracker never stopped file A's encoder")
			require.Same(t, sessionA, c.getSessionByPath(fileA), "file A's session is kept until it is destroyed")

			// It goes back to A and asks for a segment that wasn't encoded yet.
			require.NoError(t, segment(3), "a segment of the file the client went back to failed")
		})
	}
}
