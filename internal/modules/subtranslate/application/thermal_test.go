package application_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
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
