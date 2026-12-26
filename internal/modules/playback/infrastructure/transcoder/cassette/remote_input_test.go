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
		if !src.Remote {
			waitKeyframesSaved(t, c, src.Hash) // a remote source's keyframes are given
		}
		b, err := os.ReadFile(argsFile)
		require.NoError(t, err)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}

	remote := remoteSource("session-remote", "http://127.0.0.1:43999/source/session-remote?k=FAKEsecret")
	remote.Remote = true
	remote.Keyframes = []float64{0, 2, 4, 6, 8, 10}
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

// ffmpeg sends an http input through the proxy http_proxy names, 127.0.0.1 included: the
// loopback URL (and its secret) would leave the machine. ffmpeg reading the loopback source runs
// without any proxy setting and with no_proxy naming the loopback addresses; a local file's
// ffmpeg keeps the server's environment.
func TestLoopbackInputNeverGoesThroughAProxy(t *testing.T) {
	t.Setenv("http_proxy", "http://192.0.2.10:3128")
	t.Setenv("HTTPS_PROXY", "http://192.0.2.10:3128")
	t.Setenv("no_proxy", "example.invalid")
	envFile := filepath.Join(t.TempDir(), "env")
	ffmpeg := writeScript(t, "ffmpeg", `env > '`+envFile+`'
out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
f=$(printf "$out" "$start"); : > "$f"; echo "${f##*/}"
read -r _ || true`)
	c := newTestCassette(t, ffmpeg, writeScript(t, "ffprobe", sixKeyframes))

	env := func(src Source) string {
		t.Helper()
		require.NoError(t, os.WriteFile(envFile, nil, 0o644))
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := c.SessionVideoSegment(ctx, src, P480, 0, "client")
		require.NoError(t, err)
		if !src.Remote {
			waitKeyframesSaved(t, c, src.Hash) // a remote source's keyframes are given
		}
		b, err := os.ReadFile(envFile)
		require.NoError(t, err)
		return string(b)
	}

	remote := remoteSource("session-proxy", "http://127.0.0.1:43999/source/session-proxy?k=FAKEsecret")
	remote.Remote = true
	remote.Keyframes = []float64{0, 2, 4, 6, 8, 10}
	// Booleans, so a failure never prints the environment.
	got := env(remote)
	require.False(t, strings.Contains(got, "192.0.2.10"), "a proxy setting reached ffmpeg")
	require.True(t, strings.Contains(got, "no_proxy=127.0.0.1,localhost,::1\n"), "no_proxy names the loopback addresses")
	require.False(t, strings.Contains(got, "example.invalid"), "the server's no_proxy was replaced")

	local := env(FileSource("/media/local.mkv", "localhash-proxy", charMediaInfos()[0].info))
	require.True(t, strings.Contains(local, "http_proxy=http://192.0.2.10:3128"), "a local file's ffmpeg keeps the environment")
}

func TestLoopbackEnv(t *testing.T) {
	t.Setenv("ALL_PROXY", "socks5://192.0.2.10:1080")
	require.Nil(t, loopbackEnv("/media/file.mkv"))
	require.Nil(t, loopbackEnv("https://example.invalid/file.mkv"))
	env := strings.Join(loopbackEnv("http://127.0.0.1:1234/source/x?k=s"), "\n")
	require.False(t, strings.Contains(env, "192.0.2.10"))
	require.True(t, strings.Contains(env, "no_proxy=127.0.0.1,localhost"))
}

// A remote source without its keyframes fails at once: its session never runs ffprobe over the
// loopback URL (a whole download, without the input whitelists) to find them.
func TestRemoteSourceWithoutKeyframesNeverRunsFfprobe(t *testing.T) {
	probed := filepath.Join(t.TempDir(), "probed")
	c := newTestCassette(t, writeScript(t, "ffmpeg", "exit 1"), writeScript(t, "ffprobe", ": > '"+probed+"'; "+sixKeyframes))
	remote := remoteSource("session-nokf", "http://127.0.0.1:43999/source/session-nokf?k=FAKEsecret")
	remote.Remote = true
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := c.SessionMaster(ctx, remote, "client", "")
	require.ErrorIs(t, err, ErrRemoteNeedsKeyframes)
	_, statErr := os.Stat(probed)
	require.True(t, os.IsNotExist(statErr), "ffprobe ran")
}
