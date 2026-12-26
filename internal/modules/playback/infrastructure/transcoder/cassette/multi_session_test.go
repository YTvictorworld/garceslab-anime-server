package cassette

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Several people using the converter at once (plan #100, step 5): sessions are found by their
// key, each has its own pipelines and folder, and ending one leaves the others running. Run with
// -race -count=20.

const sixKeyframes = `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n10.000000,K__\n'`

// wholeFileFfmpeg writes a fake ffmpeg that, like the real one, encodes from its start segment
// to the end of the six-segment file (listing each one), then waits to be told to quit. (The
// fake of segmentFfmpeg writes only two segments, so a later segment of the same head would
// never come.)
func wholeFileFfmpeg(t *testing.T) string {
	t.Helper()
	return writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
i=$start
while [ "$i" -lt 6 ]; do
	f=$(printf "$out" "$i"); : > "$f"; echo "${f##*/}"; i=$((i+1))
done
read -r _ || true`)
}

// remoteSource is a session the way a remote stream opens one: its own key and folder (its id),
// whatever file it reads.
func remoteSource(id, input string) Source {
	return Source{Key: SessionKey(id), Input: input, Hash: id, MediaInfo: charMediaInfos()[0].info}
}

func keyedSegment(t *testing.T, c *Cassette, src Source, seg int32, client string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	path, err := c.SessionVideoSegment(ctx, src, P480, seg, client)
	require.NoError(t, err)
	return path
}

func TestSessionsByKey_TwoPeopleOnTheSameFile(t *testing.T) {
	c := newTestCassette(t, wholeFileFfmpeg(t), writeScript(t, "ffprobe", sixKeyframes))
	// Two people watch the same episode: one input, two sessions.
	alex := remoteSource("session-alex", "/media/episode.mkv")
	sam := remoteSource("session-sam", "/media/episode.mkv")

	alexSeg := keyedSegment(t, c, alex, 0, "alex")
	samSeg := keyedSegment(t, c, sam, 0, "sam")
	waitKeyframesSaved(t, c, alex.Hash)
	waitKeyframesSaved(t, c, sam.Hash)

	sa, sb := c.lookupSession(alex.Key), c.lookupSession(sam.Key)
	require.NotNil(t, sa)
	require.NotNil(t, sb)
	require.NotSame(t, sa, sb, "each person has a session")
	require.NotEqual(t, sa.Out, sb.Out, "each session has its own folder")
	require.NotEqual(t, alexSeg, samSeg)
	require.Equal(t, "/media/episode.mkv", sa.Input)
	samPipeline := pipelineOf(sb, false)
	require.NotNil(t, samPipeline)

	// The same key reaches the same session.
	keyedSegment(t, c, alex, 1, "alex")
	require.Same(t, sa, c.lookupSession(alex.Key))

	// Alex stops: only Alex's session ends, with its files.
	alexPipeline := pipelineOf(sa, false)
	require.True(t, c.CloseSession(alex.Key))
	require.False(t, c.HasSession(alex.Key))
	require.Error(t, alexPipeline.ctx.Err(), "Alex's encoder was stopped")
	require.NoFileExists(t, alexSeg)
	require.False(t, c.CloseSession(alex.Key), "closing twice finds nothing")

	// Sam goes on: same session, same encoder, files kept, next segment served.
	require.True(t, c.HasSession(sam.Key))
	require.NoError(t, samPipeline.ctx.Err(), "Sam's encoder was stopped by Alex's end")
	require.FileExists(t, samSeg)
	keyedSegment(t, c, sam, 1, "sam")
	require.Same(t, sb, c.lookupSession(sam.Key))
}

// A local file's routes keep one session per file path, next to the keyed sessions.
func TestSessionsByKey_LocalFileAdapter(t *testing.T) {
	c := newTestCassette(t, wholeFileFfmpeg(t), writeScript(t, "ffprobe", sixKeyframes))
	info := charMediaInfos()[0].info
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := c.GetVideoSegment(ctx, testMediaPath, "episodehash", info, P480, 0, "tv")
	require.NoError(t, err)
	remote := remoteSource("session-1", testMediaPath)
	keyedSegment(t, c, remote, 0, "browser")
	waitKeyframesSaved(t, c, "episodehash")
	waitKeyframesSaved(t, c, remote.Hash)

	local := c.getSessionByPath(testMediaPath)
	require.NotNil(t, local)
	require.Same(t, local, c.lookupSession(FileSource(testMediaPath, "episodehash", info).Key))
	require.NotSame(t, local, c.lookupSession(remote.Key))

	require.True(t, c.CloseSession(remote.Key))
	require.Same(t, local, c.getSessionByPath(testMediaPath), "the local file's session goes on")
	_, err = c.GetVideoSegment(ctx, testMediaPath, "episodehash", info, P480, 1, "tv")
	require.NoError(t, err)
}

// A client moving to another session stops the one it left only when nobody else plays it.
func TestSessionsByKey_TrackerPerSession(t *testing.T) {
	c := newTestCassette(t, wholeFileFfmpeg(t), writeScript(t, "ffprobe", sixKeyframes))
	shared := remoteSource("session-shared", "/media/a.mkv")
	other := remoteSource("session-other", "/media/b.mkv")

	keyedSegment(t, c, shared, 0, "alex")
	keyedSegment(t, c, shared, 0, "sam")
	waitKeyframesSaved(t, c, shared.Hash)
	sharedPipeline := pipelineOf(c.lookupSession(shared.Key), false)

	// Alex moves on; Sam still plays the shared session.
	keyedSegment(t, c, other, 0, "alex")
	waitKeyframesSaved(t, c, other.Hash)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := c.SessionMaster(ctx, other, "alex", "token") // a round trip through the tracker's queue
	require.NoError(t, err)
	time.Sleep(50 * time.Millisecond)
	require.NoError(t, sharedPipeline.ctx.Err(), "the session Sam plays was stopped when Alex left it")

	// Sam moves too: now nobody plays it, and the tracker stops it.
	keyedSegment(t, c, other, 1, "sam")
	require.Eventually(t, func() bool { return sharedPipeline.ctx.Err() != nil }, 5*time.Second, time.Millisecond,
		"the session nobody plays was never stopped")
	require.NoError(t, pipelineOf(c.lookupSession(other.Key), false).ctx.Err())
}

// Many sessions opened, served and closed at once.
func TestSessionsByKey_Concurrent(t *testing.T) {
	c := newTestCassette(t, wholeFileFfmpeg(t), writeScript(t, "ffprobe", sixKeyframes))
	const people = 6
	var wg sync.WaitGroup
	errs := make(chan error, people*4)
	for i := 0; i < people; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			src := remoteSource(fmt.Sprintf("session-%d", i), "/media/episode.mkv")
			client := fmt.Sprintf("client-%d", i)
			for seg := int32(0); seg < 4; seg += 2 {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				path, err := c.SessionVideoSegment(ctx, src, P480, seg, client)
				cancel()
				if err != nil {
					errs <- fmt.Errorf("%s segment %d: %w", src.Key, seg, err)
					return
				}
				if _, err := os.Stat(path); err != nil {
					errs <- fmt.Errorf("%s segment %d: %w", src.Key, seg, err)
					return
				}
			}
			// Half of them leave while the others are still playing.
			if i%2 == 0 {
				waitKeyframesSaved(t, c, src.Hash)
				if !c.CloseSession(src.Key) {
					errs <- fmt.Errorf("%s: no session to close", src.Key)
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	for i := 0; i < people; i++ {
		key := SessionKey(fmt.Sprintf("session-%d", i))
		require.Equal(t, i%2 == 1, c.HasSession(key), key)
		if i%2 == 1 {
			waitKeyframesSaved(t, c, string(key))
			require.NoError(t, pipelineOf(c.lookupSession(key), false).ctx.Err(), "%s was stopped by another's end", key)
		}
	}
}

// trackerState reads, on the tracker's loop, how many sessions and clients it remembers.
func trackerState(t *testing.T, c *Cassette, key SessionKey) (usage, qualities, audios, clients bool) {
	t.Helper()
	done := make(chan struct{})
	select {
	case c.tracker.inspect <- func() {
		defer close(done)
		_, usage = c.tracker.lastUsage[key]
		_, qualities = c.tracker.qualityActive[key]
		_, audios = c.tracker.audioActive[key]
		for _, info := range c.tracker.clients {
			if info.Session == key {
				clients = true
			}
		}
	}:
	case <-time.After(5 * time.Second):
		t.Fatal("the tracker's loop didn't answer")
	}
	<-done
	return
}

// Every remote playback has its own random session key: once CloseSession ends a session, the
// client tracker forgets it (its last use, its pipelines' last requests and its clients), or its
// maps would grow with every episode played.
func TestCloseSessionForgetsTheSessionInTheTracker(t *testing.T) {
	c := newTestCassette(t, wholeFileFfmpeg(t), writeScript(t, "ffprobe", sixKeyframes))
	keep := remoteSource("session-keep", "/media/episode.mkv")
	keyedSegment(t, c, keep, 0, "sam")
	for i := range 5 {
		src := remoteSource(fmt.Sprintf("session-%d", i), "/media/episode.mkv")
		keyedSegment(t, c, src, 0, fmt.Sprintf("viewer-%d", i))
		waitKeyframesSaved(t, c, src.Hash)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := c.SessionAudioSegment(ctx, src, 0, 0, fmt.Sprintf("viewer-%d", i))
		cancel()
		require.NoError(t, err)
		require.Eventually(t, func() bool {
			u, q, a, cl := trackerState(t, c, src.Key)
			return u && q && a && cl
		}, 5*time.Second, 5*time.Millisecond, "the tracker follows the session")

		require.True(t, c.CloseSession(src.Key))
		require.Eventually(t, func() bool {
			u, q, a, cl := trackerState(t, c, src.Key)
			return !u && !q && !a && !cl
		}, 5*time.Second, 5*time.Millisecond, "the tracker forgot the closed session")
	}
	u, q, _, cl := trackerState(t, c, keep.Key)
	require.True(t, u && q && cl, "a session still open is still followed")
}

// A late request for a closed session (a player still asking for a segment, a request already on
// its way) doesn't start it again with an input that no longer works: it gets ErrSessionClosed.
// A local file's session can be opened again.
func TestClosedSessionIsNotStartedAgain(t *testing.T) {
	c := newTestCassette(t, wholeFileFfmpeg(t), writeScript(t, "ffprobe", sixKeyframes))
	src := remoteSource("session-late", "/media/episode.mkv")
	keyedSegment(t, c, src, 0, "alex")
	waitKeyframesSaved(t, c, src.Hash)
	require.True(t, c.CloseSession(src.Key))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := c.SessionVideoSegment(ctx, src, P480, 1, "alex")
	require.ErrorIs(t, err, ErrSessionClosed)
	_, err = c.SessionMaster(ctx, src, "alex", "")
	require.ErrorIs(t, err, ErrSessionClosed)
	require.False(t, c.HasSession(src.Key))

	local := FileSource("/media/local.mkv", "localhash-late", charMediaInfos()[0].info)
	_, err = c.SessionVideoSegment(ctx, local, P480, 0, "sam")
	require.NoError(t, err)
	require.True(t, c.CloseSession(local.Key))
	_, err = c.SessionVideoSegment(ctx, local, P480, 0, "sam")
	require.NoError(t, err, "a local file plays again")
}
