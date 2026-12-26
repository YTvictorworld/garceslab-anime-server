package application

import (
	"context"
	"time"

	"seanime/internal/shared/thermal"
)

// ThermalEvery is how often the temperatures are read (the guard takes the median of the last
// three readings).
const ThermalEvery = 5 * time.Second

func (s *Service) thermalLoop(ctx context.Context) {
	for {
		s.CheckTemperatures()
		select {
		case <-ctx.Done():
			return
		case <-s.d.Clock.After(ThermalEvery):
		}
	}
}

// CheckTemperatures reads the sensors once and updates the thermal guard: translation pauses
// while the medians are over the limits (it never starts a new chunk; the ones running finish)
// and resumes once both are under the resume limits. When no sensor can be read, nothing pauses
// and the log says so once.
func (s *Service) CheckTemperatures() {
	if s.d.Thermometer == nil {
		return
	}
	read := func(f func() (float64, error)) thermal.Reading {
		c, err := f()
		if err != nil || c <= 0 || c > 150 {
			return thermal.Reading{}
		}
		return thermal.Reading{C: c, OK: true}
	}
	cpu, gpu := read(s.d.Thermometer.CPU), read(s.d.Thermometer.GPU)
	st, _, _ := s.current()
	s.mu.Lock()
	was := s.thermal.Paused()
	now := s.thermal.Add(cpu, gpu, st.thermalLimits())
	warn := !cpu.OK && !gpu.OK && !s.thermalWarned
	if warn {
		s.thermalWarned = true
	}
	cm, cok, gm, gok := s.thermal.Medians()
	s.mu.Unlock()
	if warn {
		s.d.Log.Warn().Msg("subtranslate: the CPU and GPU temperatures can't be read; translation won't pause when the machine runs hot (see the docs, \"Thermal guard\")")
	}
	if was != now {
		ev := s.d.Log.Info()
		if cok {
			ev = ev.Float64("cpuC", cm)
		}
		if gok {
			ev = ev.Float64("gpuC", gm)
		}
		if now {
			ev.Msg("subtranslate: the machine runs hot, translation paused")
		} else {
			ev.Msg("subtranslate: the machine cooled down, translation resumes")
		}
		s.poke()
	}
}

// ThermalPaused reports whether the thermal guard holds translation now.
func (s *Service) ThermalPaused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.thermal.Paused()
}

// DefaultThermalLimits are when translation pauses and resumes (°C), from the test server's
// thermal benchmark: pause at a CPU of 82 °C or a GPU of 80 °C, resume once the CPU is at 70 °C
// or less and the GPU at 65 °C or less. Video conversion has its own, higher limits (#100), so
// translation pauses first.
func DefaultThermalLimits() thermal.Limits {
	return thermal.Limits{CPUPause: 82, GPUPause: 80, CPUResume: 70, GPUResume: 65}
}

// thermalLimits are the settings' limits (0: the defaults).
func (s StoredSettings) thermalLimits() thermal.Limits {
	l := DefaultThermalLimits()
	if s.ThermalCPUPause > 0 {
		l.CPUPause = float64(s.ThermalCPUPause)
	}
	if s.ThermalGPUPause > 0 {
		l.GPUPause = float64(s.ThermalGPUPause)
	}
	if s.ThermalCPUResume > 0 {
		l.CPUResume = float64(s.ThermalCPUResume)
	}
	if s.ThermalGPUResume > 0 {
		l.GPUResume = float64(s.ThermalGPUResume)
	}
	return l
}
