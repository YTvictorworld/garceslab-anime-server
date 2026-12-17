package debrid_client

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"seanime/internal/modules/releases/application/autoselect"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// One INFO line per stream start, with every step's duration and nothing else: no names,
// hashes, links or tokens.
func TestStartTimingsLogLine(t *testing.T) {
	var buf bytes.Buffer
	logger := zerolog.New(&buf)

	st := newStartTimings(21, 8)
	st.setSteps(autoselect.StepTimings{
		Search:   11 * time.Second,
		Rank:     300 * time.Millisecond,
		FileList: 40 * time.Millisecond,
		Analyze:  120 * time.Millisecond,
		Probe:    4 * time.Second,
	})
	st.setAdd(900 * time.Millisecond)
	st.setLink(1100 * time.Millisecond)
	st.log(&logger, "ok")
	st.log(&logger, "failed") // once

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 1)

	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &got))
	require.Equal(t, "info", got["level"])
	require.Equal(t, "debridstream: Stream start timings", got["message"])
	require.Equal(t, "ok", got["outcome"])
	for key, want := range map[string]float64{
		"mediaId": 21, "episode": 8,
		"searchMs": 11000, "cacheCheckMs": 300, "fileListMs": 40, "analyzeMs": 120,
		"probeMs": 4000, "addMs": 900, "linkMs": 1100,
	} {
		require.Equal(t, want, got[key], key)
	}
	require.Contains(t, got, "totalMs")

	allowed := map[string]bool{"level": true, "message": true, "outcome": true, "mediaId": true, "episode": true,
		"searchMs": true, "cacheCheckMs": true, "fileListMs": true, "analyzeMs": true, "probeMs": true,
		"addMs": true, "linkMs": true, "totalMs": true}
	for k := range got {
		require.True(t, allowed[k], "unexpected field %q", k)
	}
	for _, secret := range []string{"http", "token", "magnet", "btih"} {
		require.NotContains(t, strings.ToLower(lines[0]), secret)
	}
}

// Manual selection reports its analysis as the file list step.
func TestStartTimingsManualSelection(t *testing.T) {
	var buf bytes.Buffer
	logger := zerolog.New(&buf)
	st := newStartTimings(1, 2)
	st.setManual(250 * time.Millisecond)
	st.log(&logger, "failed")
	var got map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &got))
	require.Equal(t, float64(250), got["fileListMs"])
	require.Equal(t, "failed", got["outcome"])
}
