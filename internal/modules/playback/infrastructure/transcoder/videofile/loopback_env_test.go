package videofile

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoopbackSafeEnv(t *testing.T) {
	t.Setenv("http_proxy", "http://192.0.2.10:3128")
	t.Setenv("ALL_PROXY", "socks5://192.0.2.10:1080")
	for _, local := range []string{"/media/file.mkv", "https://example.invalid/file.mkv", "http://192.0.2.1:80/x"} {
		require.Nil(t, LoopbackSafeEnv(local), local)
	}
	for _, loop := range []string{"http://127.0.0.1:1234/source/x?k=s", "http://localhost:1/x", "http://[::1]:5/x"} {
		env := strings.Join(LoopbackSafeEnv(loop), "\n")
		require.False(t, strings.Contains(env, "192.0.2.10"), loop)
		require.True(t, strings.Contains(env, "no_proxy=127.0.0.1,localhost,::1"), loop)
	}
}

// The ffprobe library can't be given an environment: a loopback URL is never handed to it.
func TestFfprobeRefusesALoopbackURL(t *testing.T) {
	_, err := (&FFprobe{}).FfprobeGetInfoContext(context.Background(), "", "http://127.0.0.1:1234/source/x?k=s", "h")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "k=s")
}
