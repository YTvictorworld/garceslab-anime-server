package cassette

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// newDestroyTestCassette returns a cassette whose ffprobe prints a few keyframes and whose ffmpeg
// only creates the file the returned path names (so the test sees whether one was started).
func newDestroyTestCassette(t *testing.T) (c *Cassette, ffmpegRan string) {
	t.Helper()
	ffmpegRan = filepath.Join(t.TempDir(), "ffmpeg-ran")
	ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n'`)
	ffmpeg := writeScript(t, "ffmpeg", `touch '`+ffmpegRan+`'`)
	return newTestCassette(t, ffmpeg, ffprobe), ffmpegRan
}

// segmentRequests are the segment requests a player sends with a cassette it got before a
// settings save destroyed it.
var segmentRequests = map[string]func(ctx context.Context, c *Cassette) error{
	"video segment": func(ctx context.Context, c *Cassette) error {
		_, err := c.GetVideoSegment(ctx, "/media/episode.mkv", "episodehash", charMediaInfos()[0].info, P480, 0, "client")
		return err
	},
	"audio segment": func(ctx context.Context, c *Cassette) error {
		_, err := c.GetAudioSegment(ctx, "/media/episode.mkv", "episodehash", charMediaInfos()[0].info, 0, 0, "client")
		return err
	},
	"video playlist": func(ctx context.Context, c *Cassette) error {
		_, err := c.GetVideoIndex(ctx, "/media/episode.mkv", "episodehash", charMediaInfos()[0].info, P480, "client", "token")
		return err
	},
}

// requireNoEncoderStarted checks that the destroyed cassette started no encoder: no session or
// pipeline was created in it and ffmpeg never ran (its tracker is stopped, so nothing would ever
// stop that ffmpeg).
func requireNoEncoderStarted(t *testing.T, c *Cassette, s *Session, ffmpegRan string) {
	t.Helper()
	if s == nil {
		require.Nil(t, c.getSessionByPath("/media/episode.mkv"), "a session was created in a destroyed transcoder")
	} else {
		s.videosMu.Lock()
		videos := len(s.videos)
		s.videosMu.Unlock()
		s.audiosMu.Lock()
		audios := len(s.audios)
		s.audiosMu.Unlock()
		require.Zero(t, videos+audios, "an encoding pipeline was created in a destroyed session")
	}
	require.NoFileExists(t, ffmpegRan, "ffmpeg was started by a destroyed transcoder")
}

// Regression test (#247): a request keeps the cassette it started with. When a settings save (or a
// stream shutdown) destroyed that cassette, the request could still create a new session in it,
// and then an ffmpeg that nobody stops (the cassette's tracker is stopped). After Destroy the
// request must get an error and start nothing.
func TestDestroyedTranscoderStartsNoSession(t *testing.T) {
	for name, request := range segmentRequests {
		t.Run(name, func(t *testing.T) {
			c, ffmpegRan := newDestroyTestCassette(t)
			c.Destroy()

			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			require.ErrorIs(t, request(ctx, c), ErrDestroyed)
			requireNoEncoderStarted(t, c, nil, ffmpegRan)
		})
	}
}

// Same bug, second way in (#247): the request got its session just before the cassette was
// destroyed, and asks it for a segment just after. The destroyed session must not create a
// pipeline or start ffmpeg.
func TestDestroyedSessionStartsNoEncoder(t *testing.T) {
	for name, kind := range map[string]func(ctx context.Context, s *Session) error{
		"video segment": func(ctx context.Context, s *Session) error {
			_, err := s.GetVideoSegment(ctx, P480, 0)
			return err
		},
		"audio segment": func(ctx context.Context, s *Session) error {
			_, err := s.GetAudioSegment(ctx, 0, 0)
			return err
		},
		"video playlist": func(_ context.Context, s *Session) error {
			_, err := s.GetVideoIndex(P480, "token")
			return err
		},
		"audio playlist": func(_ context.Context, s *Session) error {
			_, err := s.GetAudioIndex(0, "token")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, ffmpegRan := newDestroyTestCassette(t)
			s, err := c.getSession(context.Background(), "/media/episode.mkv", "episodehash", charMediaInfos()[0].info)
			require.NoError(t, err)
			waitKeyframesSaved(t, c, "episodehash")
			c.Destroy()

			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			require.ErrorIs(t, kind(ctx, s), ErrDestroyed)
			requireNoEncoderStarted(t, c, s, ffmpegRan)
		})
	}
}

// A live cassette still serves segments: the same requests start the encoder.
func TestLiveTranscoderStartsTheEncoder(t *testing.T) {
	c, ffmpegRan := newDestroyTestCassette(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = c.GetVideoSegment(ctx, "/media/episode.mkv", "episodehash", charMediaInfos()[0].info, P480, 0, "client")
	}()
	waitKeyframesSaved(t, c, "episodehash")
	require.Eventually(t, func() bool {
		_, err := os.Stat(ffmpegRan)
		return err == nil
	}, 5*time.Second, 10*time.Millisecond)
	cancel() // don't wait for the segment (the fake ffmpeg makes none), only start it
	<-done
}
