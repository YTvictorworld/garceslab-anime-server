package application_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/infrastructure/files"
)

// slowResultFiles holds the finished file's write until released, and records whether the job
// already said "done" in the database while the file was being written.
type slowResultFiles struct {
	*files.Files
	h       *harness
	release chan struct{}
	mu      sync.Mutex
	writing bool
	early   []domain.JobStatus
}

func (f *slowResultFiles) SaveResult(id, ext string, data []byte) error {
	f.mu.Lock()
	f.writing = true
	f.mu.Unlock()
	<-f.release
	return f.Files.SaveResult(id, ext, data)
}

// CI failure (TestRegression2SwitchSourceWithChunkInFlight, "not found"): a save of the job from
// another goroutine published "done" before the finished file was written, so a client asking
// for the file in between got "not found". The job only says "done" once its file exists.
func TestDoneOnlyOnceTheFileExists(t *testing.T) {
	h := newHarness(t)
	h.stop()
	sf := &slowResultFiles{Files: h.files, h: h, release: make(chan struct{})}
	svc := application.New(application.Deps{Store: h.store, Files: sf, Extractor: h.ext, NewLLM: func(string, string) application.LLM { return h.llm },
		Prefs: h.prefs, Events: h.ev, Clock: h.clock, Log: zerolog.Nop()})
	require.NoError(t, svc.Start(context.Background()))
	defer svc.Stop(context.Background())
	require.Eventually(t, func() bool { return svc.Info(context.Background()).Online }, 5*time.Second, 5*time.Millisecond)
	f := file(990)
	h.ext.add(f, english(), 30)
	st := svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Eventually(t, func() bool { sf.mu.Lock(); defer sf.mu.Unlock(); return sf.writing }, 30*time.Second, time.Millisecond)
	// While the file is being written, nothing says "done" and the file isn't offered.
	s, err := svc.JobStatusFor(context.Background(), st.JobID, "")
	require.NoError(t, err)
	require.NotEqual(t, subtranslate.StateReady, s.State)
	j, err := h.store.GetJob(context.Background(), st.JobID)
	require.NoError(t, err)
	require.NotEqual(t, domain.JobDone, j.Status)
	close(sf.release)
	require.Eventually(t, func() bool {
		s, _ := svc.JobStatusFor(context.Background(), st.JobID, "")
		return s.State == subtranslate.StateReady
	}, 30*time.Second, time.Millisecond)
	_, _, err = svc.ResultFile(context.Background(), st.JobID)
	require.NoError(t, err, "once it says done, the file is there")
}
