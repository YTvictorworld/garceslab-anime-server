package cassette

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A remote source (the loopback URL of a debrid stream, plan #100 step 6) makes ffmpeg reconnect
// and accept only HTTP over TCP and the video container formats; a local file's command is
// unchanged.
func TestRemoteSourceInputOptions(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	ffmpeg := writeScript(t, "ffmpeg", `printf '%s\n' "$@" >> '`+argsFile+`'
out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
f=$(printf "$out" "$start"); : > "$f"; echo "${f##*/}"
read -r _ || true`)
	c := newTestCassette(t, ffmpeg, writeScript(t, "ffprobe", sixKeyframes))

	read := func(src Source) []string {
		t.Helper()
		require.NoError(t, os.WriteFile(argsFile, nil, 0o644))
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := c.SessionVideoSegment(ctx, src, P480, 0, "client")
		require.NoError(t, err)
		waitKeyframesSaved(t, c, src.Hash)
		b, err := os.ReadFile(argsFile)
		require.NoError(t, err)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}

	remote := remoteSource("session-remote", "http://127.0.0.1:43999/source/session-remote?k=FAKEsecret")
	remote.Remote = true
	args := read(remote)
	i := indexOf(args, "-i")
	require.Greater(t, i, 0)
	require.Equal(t, remote.Input, args[i+1])
	before := strings.Join(args[:i], " ")
	require.Contains(t, before, "-protocol_whitelist http,tcp")
	require.Contains(t, before, "-format_whitelist matroska,webm,mov,mp4")
	require.Contains(t, before, "-reconnect 1")

	local := read(FileSource("/media/local.mkv", "localhash", charMediaInfos()[0].info))
	joined := strings.Join(local, " ")
	require.NotContains(t, joined, "-protocol_whitelist")
	require.NotContains(t, joined, "-reconnect")
	require.Equal(t, "/media/local.mkv", local[indexOf(local, "-i")+1])
}

func indexOf(xs []string, x string) int {
	for i, v := range xs {
		if v == x {
			return i
		}
	}
	return -1
}
