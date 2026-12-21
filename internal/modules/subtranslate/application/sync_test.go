package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
)

// Adenda 4: a Spanish track 1.5 s early is corrected against the English one of the same file;
// nothing is translated.
func TestEarlySpanishTrackIsResynced(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{AutoSync: ptr(true)})
	require.NoError(t, err)
	f := file(70)
	h.ext.add(f, append(english(), domain.Track{Number: 4, Codec: domain.CodecASS, Languages: []string{"es"}}), 60)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Equal(t, subtranslate.StateHasSpanish, st.State)
	require.NotNil(t, st.Sync)
	var sync subtranslate.JobStatus
	require.Eventually(t, func() bool {
		sync = *h.svc.FileStatus(context.Background(), req(f, 1, "tv1")).Sync
		return sync.State == subtranslate.StateReady
	}, 30*time.Second, 5*time.Millisecond)
	require.NotNil(t, sync.Track)
	require.Equal(t, domain.SyncedTrackTitle(), sync.Track.Title)
	lines, err := h.svc.Lines(context.Background(), sync.JobID, 0, "source")
	require.NoError(t, err)
	require.Len(t, lines.Lines, 60)
	for _, l := range lines.Lines {
		want := float64(l.ReadOrder * 4)
		require.InDelta(t, want, l.Start, 0.3, "line %d back in time with the English one", l.ReadOrder)
		require.False(t, l.Pending)
	}
	b, _ := h.llm.Counts()
	require.Zero(t, b, "a timing correction never uses the model")
}

func TestResyncLeavesAGoodTrackAlone(t *testing.T) {
	var es, en []domain.Line
	for i := 0; i < 60; i++ {
		s := time.Duration(i) * 4 * time.Second
		en = append(en, domain.Line{ReadOrder: i, Start: s, End: s + 3*time.Second, Text: "Where were you?"})
		es = append(es, domain.Line{ReadOrder: i, Start: s, End: s + 3*time.Second, Text: "¿Dónde estabas?"})
	}
	out, report := application.Resync(domain.CodecSRT, es, domain.CodecSRT, en)
	require.Equal(t, "ok", string(report.Mode))
	require.Equal(t, es, out)
}
