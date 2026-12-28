package application_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
)

type fakeThermo struct {
	mu       sync.Mutex
	cpu, gpu float64
	err      error
}

func (f *fakeThermo) set(cpu, gpu float64, err error) {
	f.mu.Lock()
	f.cpu, f.gpu, f.err = cpu, gpu, err
	f.mu.Unlock()
}
func (f *fakeThermo) CPU() (float64, error) { f.mu.Lock(); defer f.mu.Unlock(); return f.cpu, f.err }
func (f *fakeThermo) GPU() (float64, error) { f.mu.Lock(); defer f.mu.Unlock(); return f.gpu, f.err }

func (h *harness) withThermometer(th application.Thermometer) {
	h.stop()
	h.svc = application.New(application.Deps{Store: h.store, Files: h.files, Extractor: h.ext, NewLLM: func(string, string) application.LLM { return h.llm },
		Prefs: h.prefs, Events: h.ev, Clock: h.clock, Log: zerolog.Nop(), Thermometer: th})
	require.NoError(h.t, h.svc.Start(context.Background()))
	h.t.Cleanup(h.stop)
	require.Eventually(h.t, func() bool { return h.svc.Info(context.Background()).Online }, 5*time.Second, 5*time.Millisecond)
}

// Hot medians (not one spike) pause new chunks; cooling under the resume limits continues.
func TestThermalGuardPausesAndResumes(t *testing.T) {
	h := newHarness(t)
	th := &fakeThermo{cpu: 60, gpu: 60}
	h.withThermometer(th)
	// A single 97 °C CPU reading between normal ones doesn't pause.
	th.set(97, 60, nil)
	h.svc.CheckTemperatures()
	th.set(60, 60, nil)
	h.svc.CheckTemperatures()
	require.False(t, h.svc.ThermalPaused())
	th.set(60, 85, nil)
	h.svc.CheckTemperatures()
	h.svc.CheckTemperatures()
	require.True(t, h.svc.ThermalPaused(), "the GPU median over 80 °C pauses")
	info := h.svc.Info(context.Background())
	require.True(t, info.ThermalPaused)
	require.Equal(t, 85.0, info.GPUTempC)

	f := file(91)
	h.ext.add(f, english(), 20)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	// Extraction goes on; no chunk starts while paused.
	require.Eventually(t, func() bool {
		l, _ := h.svc.Lines(context.Background(), st.JobID, 0, "source")
		return l.Complete
	}, 10*time.Second, time.Millisecond)
	b, _ := h.llm.Counts()
	require.Zero(t, b)
	require.Equal(t, 0, h.svc.Info(context.Background()).Running)

	th.set(60, 70, nil) // under the pause limit, over the resume one
	for i := 0; i < 3; i++ {
		h.svc.CheckTemperatures()
	}
	require.True(t, h.svc.ThermalPaused())
	th.set(60, 64, nil)
	for i := 0; i < 3; i++ {
		h.svc.CheckTemperatures()
	}
	require.False(t, h.svc.ThermalPaused())
	h.waitDone(st.JobID)
}

// Sensors that can't be read never pause (and warn once).
func TestThermalGuardWithoutSensors(t *testing.T) {
	h := newHarness(t)
	th := &fakeThermo{err: errors.New("no sensor")}
	h.withThermometer(th)
	for i := 0; i < 5; i++ {
		h.svc.CheckTemperatures()
	}
	require.False(t, h.svc.ThermalPaused())
	f := file(92)
	h.ext.add(f, english(), 10)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	h.waitDone(st.JobID)
}

// The optional pause between batches: after a chunk, the next one waits that long.
func TestPauseBetweenBatches(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{BatchPauseSec: ptr(4), Slots: ptr(1)})
	require.NoError(t, err)
	f := file(93)
	h.ext.add(f, english(), 40)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Eventually(t, func() bool { b, _ := h.llm.Counts(); return b == 1 }, 10*time.Second, time.Millisecond)
	require.Eventually(t, func() bool { return h.svc.Info(context.Background()).Running == 0 }, 10*time.Second, time.Millisecond)
	_, _ = h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{}) // wake the scheduler
	b, _ := h.llm.Counts()
	require.Equal(t, 1, b, "no second batch before the pause ends")
	for i := 0; i < 20; i++ {
		s, _ := h.svc.JobStatusFor(context.Background(), st.JobID, "")
		if s.State == subtranslate.StateReady {
			break
		}
		h.clock.Add(4 * time.Second)
		_, _ = h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{})
		require.Eventually(t, func() bool { return h.svc.Info(context.Background()).Running == 0 }, 10*time.Second, time.Millisecond)
	}
	h.waitDone(st.JobID)
}

// Test server: a job translated a few minutes around the viewer and then idled at 99 % because
// reading the rest of the subtitles kept failing. A started job finishes the episode: after a
// few failed readings, with the lines it has.
func TestJobFinishesWhenTheRestCantBeRead(t *testing.T) {
	h := newHarness(t)
	f := file(94)
	h.ext.add(f, english(), 60)
	h.ext.mu.Lock()
	h.ext.partial = 25
	h.ext.mu.Unlock()
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	// A format problem stops each reading at the same place, without new lines: after a few
	// readings the episode is finished with the lines read.
	require.Eventually(t, func() bool {
		h.clock.Add(6 * time.Minute) // past any retry wait
		_, _ = h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{})
		s, _ := h.svc.JobStatusFor(context.Background(), st.JobID, "")
		return s.State == subtranslate.StateReady
	}, 30*time.Second, 5*time.Millisecond)
	s := h.waitDone(st.JobID)
	require.Equal(t, 100, s.Progress)
	lines, _ := h.svc.Lines(context.Background(), st.JobID, 0, "source")
	require.Len(t, lines.Lines, 25)
	require.True(t, lines.Complete)
}

// Review: link, HTTP and network errors are retried for as long as they last; they never finish
// an episode with lines missing.
func TestTransientReadErrorsNeverCompleteTheEpisode(t *testing.T) {
	h := newHarness(t)
	f := file(95)
	h.ext.add(f, english(), 60)
	h.ext.mu.Lock()
	h.ext.partial, h.ext.partialErr = 25, errors.New("extract: open link: temporary failure")
	h.ext.mu.Unlock()
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	for i := 0; i < 10; i++ {
		// Each poll moves the clock past any wait and wakes the scheduler, until one more reading
		// has run (whenever the previous one ended).
		require.Eventually(t, func() bool {
			h.clock.Add(6 * time.Minute)
			_, _ = h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{})
			h.ext.mu.Lock()
			defer h.ext.mu.Unlock()
			return h.ext.reads >= i+2
		}, 10*time.Second, 5*time.Millisecond)
	}
	s, _ := h.svc.JobStatusFor(context.Background(), st.JobID, "")
	require.NotEqual(t, subtranslate.StateReady, s.State, "never finished with lines missing")
	lines, _ := h.svc.Lines(context.Background(), st.JobID, 0, "source")
	require.False(t, lines.Complete)
	// When the link works again, the episode is read in full.
	h.ext.mu.Lock()
	h.ext.partial, h.ext.partialErr = 0, nil
	h.ext.mu.Unlock()
	require.Eventually(t, func() bool {
		h.clock.Add(6 * time.Minute)
		_, _ = h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{})
		s, _ := h.svc.JobStatusFor(context.Background(), st.JobID, "")
		return s.State == subtranslate.StateReady
	}, 30*time.Second, 5*time.Millisecond)
	lines, _ = h.svc.Lines(context.Background(), st.JobID, 0, "source")
	require.Len(t, lines.Lines, 60)
}

func (h *harness) nudgeUntil(cond func() bool) {
	h.t.Helper()
	require.Eventually(h.t, func() bool {
		h.clock.Add(6 * time.Minute)
		_, _ = h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{})
		return cond()
	}, 30*time.Second, 5*time.Millisecond)
}

func (h *harness) reads() int {
	h.ext.mu.Lock()
	defer h.ext.mu.Unlock()
	return h.ext.reads
}

// Re-review: a file whose subtitles can't be read fails clearly instead of retrying for ever at
// 0 %: at once for an unreadable file, and after four format failures in a row with no line.
func TestUnreadableSubtitlesFailTheJob(t *testing.T) {
	h := newHarness(t)
	f := file(96)
	h.ext.add(f, english(), 30)
	h.ext.mu.Lock()
	h.ext.failWith = fmt.Errorf("%w: encrypted track", application.ErrUnreadable)
	h.ext.mu.Unlock()
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Eventually(t, func() bool {
		s, _ := h.svc.JobStatusFor(context.Background(), st.JobID, "")
		return s.State == subtranslate.StateFailed
	}, 10*time.Second, time.Millisecond)

	g := file(97)
	h.ext.add(g, english(), 30)
	h.ext.mu.Lock()
	h.ext.failWith = fmt.Errorf("%w: no cluster found", application.ErrSourceFormat)
	h.ext.mu.Unlock()
	st2 := h.svc.StreamStatus(context.Background(), req(g, 1, "tv1"))
	h.nudgeUntil(func() bool {
		s, _ := h.svc.JobStatusFor(context.Background(), st2.JobID, "")
		return s.State == subtranslate.StateFailed
	})
	s, _ := h.svc.JobStatusFor(context.Background(), st2.JobID, "")
	require.Contains(t, s.Error, "can't be read")
}

// Re-review: progress resets the count before it is checked, so a reading that brought lines
// and then stopped never closes the episode early.
func TestProgressResetsTheFormatCountFirst(t *testing.T) {
	h := newHarness(t)
	f := file(98)
	h.ext.add(f, english(), 60)
	// Three readings stop at line 20 (the count reaches 3); every later one gets a little
	// further (progress) and stops again.
	h.ext.mu.Lock()
	h.ext.partialSeq = []int{20, 20, 20, 30, 32, 34, 36, 38, 40}
	h.ext.mu.Unlock()
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	h.nudgeUntil(func() bool { return h.reads() >= 6 })
	require.Eventually(t, func() bool { return h.svc.Info(context.Background()).Running == 0 }, 10*time.Second, time.Millisecond)
	lines, _ := h.svc.Lines(context.Background(), st.JobID, 0, "source")
	require.False(t, lines.Complete, "progress started the count again")
}

// Re-review: progress also resets the growing wait between failed readings (10 s again, not
// the 5 minutes reached after many failures without progress).
func TestProgressResetsTheRetryWait(t *testing.T) {
	h := newHarness(t)
	f := file(99)
	h.ext.add(f, english(), 60)
	h.ext.mu.Lock()
	h.ext.clock = h.clock
	h.ext.partialErr = errors.New("extract: open link: temporary failure")
	h.ext.partialSeq = []int{20, 20, 20, 20, 20, 20, 30, 30}
	h.ext.mu.Unlock()
	h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	// Big steps until the 6th reading has started (the wait has grown to 5 minutes), then only
	// 11 s steps: the 7th reading makes progress and the 8th must come after the short wait. (A
	// big step after the 7th made the test measure that step instead.)
	h.nudgeUntil(func() bool { return h.reads() >= 6 })
	require.Eventually(t, func() bool {
		h.clock.Add(11 * time.Second)
		_, _ = h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{})
		return h.reads() >= 8
	}, 20*time.Second, 5*time.Millisecond)
	h.ext.mu.Lock()
	gap := h.ext.starts[7].Sub(h.ext.starts[6])
	h.ext.mu.Unlock()
	require.Less(t, gap, 2*time.Minute, "after progress the next retry comes after the short wait")
}

// Test-server run (#100): a job whose source is an OCR track with no lines yet (an old empty one
// being run again) retried every few seconds on "no SRT cues found". A source that isn't ready
// ends the job at once, without retries; the OCR's "ready" event starts a new one.
func TestSourceNotReadyEndsTheJobWithoutRetries(t *testing.T) {
	h := newHarness(t)
	f := file(99)
	h.ext.add(f, english(), 30)
	h.ext.mu.Lock()
	h.ext.failWith = fmt.Errorf("%w: OCR track 3", application.ErrSourceNotReady)
	h.ext.mu.Unlock()
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Eventually(t, func() bool {
		s, _ := h.svc.JobStatusFor(context.Background(), st.JobID, "")
		return s.State == subtranslate.StateFailed
	}, 10*time.Second, time.Millisecond)
	s, _ := h.svc.JobStatusFor(context.Background(), st.JobID, "")
	require.Contains(t, s.Error, "aren't recognised yet")
	require.Equal(t, 1, h.reads(), "read once, not retried")
}

// #376 review: while the thermal guard holds new chunks, warming the model would only take GPU
// memory from the video converter: it waits until it cools.
func TestNoWarmWhileTheThermalGuardHolds(t *testing.T) {
	h := newHarness(t)
	th := &fakeThermo{cpu: 60, gpu: 60}
	h.withThermometer(th)
	h.svc.Warm(context.Background(), 1)
	require.Equal(t, 1, h.llm.Warms(), "cool: the model loads")
	th.set(60, 85, nil)
	h.svc.CheckTemperatures()
	h.svc.CheckTemperatures()
	require.True(t, h.svc.ThermalPaused())
	h.svc.Warm(context.Background(), 1)
	require.Equal(t, 1, h.llm.Warms(), "hot: no load")
}
