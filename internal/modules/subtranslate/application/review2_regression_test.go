package application_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
)

// R1: a sync job interrupted by a graceful stop is failed for good; Retry then loads it as a
// translation job that never finishes.
func TestRegression2SyncStopFailsThenRetryHangs(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{AutoSync: ptr(true)})
	require.NoError(t, err)
	f := file(901)
	h.ext.add(f, append(english(), domain.Track{Number: 4, Codec: domain.CodecASS, Languages: []string{"es"}}), 60)
	blk := make(chan struct{})
	h.ext.mu.Lock()
	h.ext.block = blk
	h.ext.mu.Unlock()
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.NotNil(t, st.Sync)
	id := st.Sync.JobID
	require.Eventually(t, func() bool { h.ext.mu.Lock(); defer h.ext.mu.Unlock(); return h.ext.reads >= 1 }, 5*time.Second, time.Millisecond)
	h.stop()
	h.ext.mu.Lock()
	h.ext.block = nil
	h.ext.mu.Unlock()
	h.start()
	j, err := h.store.GetJob(context.Background(), id)
	require.NoError(t, err)
	t.Logf("after graceful stop: status=%s error=%q", j.Status, j.Error)
	again := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	t.Logf("StreamStatus again: sync state=%s", again.Sync.State)
	rs, err := h.svc.Retry(context.Background(), id, "", 1)
	t.Logf("retry: state=%s err=%v", rs.State, err)
	require.Eventually(t, func() bool {
		s2, _ := h.svc.JobStatusFor(context.Background(), id, "")
		return s2.State == subtranslate.StateReady
	}, 30*time.Second, 5*time.Millisecond, "an interrupted timing correction finishes after the restart")
}

// R2: a sync job left queued by a crash is resumed as a translation job and never finishes.
func TestRegression2SyncResumedAfterCrashHangs(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{AutoSync: ptr(true)})
	require.NoError(t, err)
	f := file(902)
	h.ext.add(f, append(english(), domain.Track{Number: 4, Codec: domain.CodecASS, Languages: []string{"es"}}), 60)
	h.stop()
	now := h.clock.Now()
	j := application.Job{ID: "abcdef0123456789abcdef0123456789", Kind: application.KindSync, File: f, MediaID: 100, Episode: 5, SourceTrack: 4,
		SourceLang: "es", SourceCodec: domain.CodecASS, Target: "es", Preset: "sync", Status: domain.JobQueued, CreatedAt: now, UpdatedAt: now, LastAccessAt: now}
	j.ResultKey = "synckey902"
	_, _, err = h.store.CreateJob(context.Background(), j)
	require.NoError(t, err)
	h.start()
	require.Eventually(t, func() bool {
		s, _ := h.svc.JobStatusFor(context.Background(), j.ID, "")
		return s.State == subtranslate.StateReady
	}, 30*time.Second, 5*time.Millisecond)
	s, _ := h.svc.JobStatusFor(context.Background(), j.ID, "")
	t.Logf("resumed sync job: state=%s", s.State)
	l, _ := h.svc.Lines(context.Background(), j.ID, 0, "source")
	pend := 0
	for _, x := range l.Lines {
		if x.Pending {
			pend++
		}
	}
	t.Logf("lines=%d pending=%d", len(l.Lines), pend)
	require.Equal(t, subtranslate.StateReady, s.State)
}

// R3: switching a suspicious source while a chunk of the old track is in flight.
type switchExt struct {
	mu      sync.Mutex
	release chan struct{}
	second  bool
}

func (x *switchExt) Tracks(context.Context, domain.FileRef) (application.FileTracks, error) {
	return application.FileTracks{Tracks: []domain.Track{
		{Number: 3, UID: 77, Codec: domain.CodecASS, Languages: []string{"en"}},
		{Number: 5, UID: 78, Codec: domain.CodecASS, Languages: []string{"en"}},
	}, Headers: map[int]string{3: "[Script Info]\n", 5: "[Script Info]\n"}, Duration: 24 * time.Minute}, nil
}

func (x *switchExt) Lines(ctx context.Context, f domain.FileRef, track int, focus time.Duration, emit func([]domain.Line) error) error {
	n, name := 20, "Alpha"
	if track == 5 {
		n, name = 60, "Bravo"
		x.mu.Lock()
		x.second = true
		x.mu.Unlock()
	}
	var all []domain.Line
	for i := 0; i < n; i++ {
		s := time.Duration(i) * 4 * time.Second
		all = append(all, domain.Line{ReadOrder: i, Start: s, End: s + 3*time.Second, Style: "Default",
			Text: fmt.Sprintf("Where were you yesterday %s, my friend number %d?", name, i)})
	}
	if err := emit(all); err != nil {
		return err
	}
	if track == 3 {
		select {
		case <-x.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func TestRegression2SwitchSourceWithChunkInFlight(t *testing.T) {
	h := newHarness(t)
	h.stop()
	x := &switchExt{release: make(chan struct{})}
	svc := application.New(application.Deps{Store: h.store, Files: h.files, Extractor: x, NewLLM: func(string, string) application.LLM { return h.llm },
		Prefs: h.prefs, Events: h.ev, Clock: h.clock, Log: zerolog.Nop()})
	require.NoError(t, svc.Start(context.Background()))
	defer svc.Stop(context.Background())
	require.Eventually(t, func() bool { return svc.Info(context.Background()).Online }, 5*time.Second, 5*time.Millisecond)
	gate := make(chan struct{})
	h.llm.SetGate(gate)
	f := file(903)
	st := svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.NotEmpty(t, st.JobID)
	require.Eventually(t, func() bool { return svc.Info(context.Background()).Running > 0 }, 5*time.Second, 5*time.Millisecond)
	close(x.release) // the old track (20 lines) finishes: suspicious, switch to track 5
	require.Eventually(t, func() bool { x.mu.Lock(); defer x.mu.Unlock(); return x.second }, 5*time.Second, time.Millisecond)
	h.llm.SetGate(nil)
	close(gate)
	var final subtranslate.JobStatus
	require.Eventually(t, func() bool {
		final, _ = svc.JobStatusFor(context.Background(), st.JobID, "")
		return final.State == subtranslate.StateReady
	}, 20*time.Second, 5*time.Millisecond)
	data, _, err := svc.ResultFile(context.Background(), st.JobID)
	require.NoError(t, err)
	n := strings.Count(string(data), "Alpha")
	t.Logf("lines with the old track's name in the final file: %d", n)
	require.Zero(t, n, "translations of the old track ended up on the new track's lines")
}
