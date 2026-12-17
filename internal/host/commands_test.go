package host

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// "seanime trackprobe-stats" still prints the track probe cache report (it moved from main.go to
// the releases module, refactor step S-14); any other argument starts the server.
func TestRunCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	code, handled := RunCommand([]string{"trackprobe-stats", "--dir", t.TempDir()}, &out, &errOut)
	require.True(t, handled)
	require.Equal(t, 0, code, errOut.String())
	require.NotEmpty(t, out.String())

	code, handled = RunCommand([]string{"trackprobe-stats", "--nope"}, &out, &errOut)
	require.True(t, handled)
	require.Equal(t, 2, code)
	require.True(t, strings.Contains(errOut.String(), "Usage: seanime trackprobe-stats"))

	for _, args := range [][]string{nil, {}, {"--datadir", "/x"}, {"serve"}} {
		_, handled = RunCommand(args, &out, &errOut)
		require.False(t, handled, args)
	}
}
