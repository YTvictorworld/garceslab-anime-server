package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"

	"github.com/stretchr/testify/require"
)

func TestRegressionSeqGoesBackwardsAfterRestart(t *testing.T) {
	h := newHarness(t)
	f := file(53)
	h.ext.add(f, english(), 80)
	gate := make(chan struct{}, 100)
	gate <- struct{}{}
	gate <- struct{}{}
	h.llm.SetGate(gate)
	blk := make(chan struct{})
	h.ext.mu.Lock()
	h.ext.block = blk
	h.ext.mu.Unlock()
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Eventually(t, func() bool {
		s, _ := h.svc.JobStatusFor(context.Background(), st.JobID, "tv1")
		return s.Progress > 0 && h.svc.Info(context.Background()).Running == 2
	}, 5*time.Second, 5*time.Millisecond)
	close(blk) // the rest of the source arrives after the first parts
	var seen int64
	doneBefore := 0
	require.Eventually(t, func() bool {
		l, _ := h.svc.Lines(context.Background(), st.JobID, 0, "source")
		s, _ := h.svc.JobStatusFor(context.Background(), st.JobID, "tv1")
		seen = l.Seq
		doneBefore = 0
		for _, x := range l.Lines {
			if !x.Pending {
				doneBefore++
			}
		}
		return l.Complete && s.Progress > 0 && h.svc.Info(context.Background()).Running == 2
	}, 5*time.Second, 5*time.Millisecond)
	h.stop()
	h.llm.SetGate(nil)
	h.start()
	h.waitDone(st.JobID)
	later, _ := h.svc.Lines(context.Background(), st.JobID, seen, "source")
	t.Logf("client seq %d, done before restart %d, new lines returned %d, final seq %d", seen, doneBefore, len(later.Lines), later.Seq)
	require.Equal(t, 80-doneBefore, len(later.Lines), "a client catching up with since=<last seq> misses lines")
}

func TestRegressionCancelIsOverwrittenByInflightChunk(t *testing.T) {
	h := newHarness(t)
	f := file(50)
	h.ext.add(f, english(), 60)
	gate := make(chan struct{})
	h.llm.SetGate(gate)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Eventually(t, func() bool { return h.svc.Info(context.Background()).Running == 2 }, 5*time.Second, 5*time.Millisecond)
	require.NoError(t, h.svc.Cancel(context.Background(), st.JobID))
	require.Eventually(t, func() bool { return h.svc.Info(context.Background()).Running == 0 }, 5*time.Second, 5*time.Millisecond)
	time.Sleep(100 * time.Millisecond)
	j, err := h.store.GetJob(context.Background(), st.JobID)
	require.NoError(t, err)
	require.Equal(t, domain.JobCancelled, j.Status, "cancelled job was overwritten")
}

func TestRegressionResumeOfFullyTranslatedJobFinishes(t *testing.T) {
	h := newHarness(t)
	f := file(51)
	h.ext.add(f, english(), 20)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	h.waitDone(st.JobID)
	h.stop()
	// Crash after the last part was appended but before finishJob saved "done".
	j, err := h.store.GetJob(context.Background(), st.JobID)
	require.NoError(t, err)
	j.Status = domain.JobTranslating
	require.NoError(t, h.store.UpdateJob(context.Background(), j))
	h.start()
	require.Eventually(t, func() bool {
		s, err := h.svc.JobStatusFor(context.Background(), st.JobID, "")
		return err == nil && s.State == "ready"
	}, 3*time.Second, 10*time.Millisecond, "job never finishes after restart")
	_ = application.ErrNotFound
}

func TestRegressionFallbackLineInFinishedFileIsSemiTransparent(t *testing.T) {
	h := newHarness(t)
	f := file(52)
	h.ext.add(f, english(), 20)
	h.llm.SetOnBatch(func(r application.BatchRequest, texts map[int]string) (map[int]string, error) {
		delete(texts, 5)
		return texts, nil
	})
	h.llm.SetOnLine(func(r application.LineRequest, out string) (string, error) {
		if strings.Contains(r.Prompt, "number 5:") {
			return "", nil
		}
		return out, nil
	})
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	done := h.waitDone(st.JobID)
	require.Equal(t, 1, done.FallbackLines)
	lines, _ := h.svc.Lines(context.Background(), st.JobID, 0, "source")
	for _, l := range lines.Lines {
		if l.ReadOrder == 5 {
			require.True(t, l.Pending, "Lines() shows it semi-transparent")
		}
	}
	data, _, err := h.svc.ResultFile(context.Background(), st.JobID)
	require.NoError(t, err)
	for _, ln := range strings.Split(string(data), "\n") {
		if strings.Contains(ln, "number 5:") {
			require.Contains(t, ln, domain.GapStyle, "fallback line in the finished file: %s", ln)
		}
	}
}
