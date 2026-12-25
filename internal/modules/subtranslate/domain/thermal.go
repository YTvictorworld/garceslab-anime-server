package domain

import "sort"

// ThermalLimits are when translation pauses and resumes (°C). The defaults come from the test
// server's thermal benchmark: pause at a CPU of 82 °C or a GPU of 80 °C, resume once the CPU is
// at 70 °C or less and the GPU at 65 °C or less.
type ThermalLimits struct {
	CPUPause  float64
	GPUPause  float64
	CPUResume float64
	GPUResume float64
}

// DefaultThermalLimits are the measured defaults.
func DefaultThermalLimits() ThermalLimits {
	return ThermalLimits{CPUPause: 82, GPUPause: 80, CPUResume: 70, GPUResume: 65}
}

// ThermalSamples is how many readings the median takes (one every 5 s): a single CPU reading
// jumps 15–25 °C for less than 5 s, even when idle, so one reading never decides anything.
const ThermalSamples = 3

// ThermalGuard decides whether translation pauses because the machine runs hot, from the
// median of the last readings of each sensor, with a gap between pausing and resuming. A sensor
// that can't be read doesn't take part, and its history is dropped: with no valid data nothing
// pauses (and a pause in progress ends).
type ThermalGuard struct {
	cpu, gpu []float64
	paused   bool
}

// Reading is one sensor reading (OK false: it couldn't be read).
type Reading struct {
	C  float64
	OK bool
}

// push adds a reading; one that can't be read clears that sensor's history: old values must not
// keep deciding (a sensor that stopped during a pause would hold it for ever, and the status
// would keep showing its last temperature).
func push(s []float64, r Reading) []float64 {
	if !r.OK {
		return nil
	}
	s = append(s, r.C)
	if len(s) > ThermalSamples {
		s = s[len(s)-ThermalSamples:]
	}
	return s
}

// median of the readings; ok false until there are ThermalSamples of them.
func median(s []float64) (float64, bool) {
	if len(s) < ThermalSamples {
		return 0, false
	}
	c := append([]float64(nil), s...)
	sort.Float64s(c)
	return c[len(c)/2], true
}

// Add records a reading of each sensor and returns whether translation is paused now.
func (g *ThermalGuard) Add(cpu, gpu Reading, l ThermalLimits) bool {
	g.cpu, g.gpu = push(g.cpu, cpu), push(g.gpu, gpu)
	cm, cok := median(g.cpu)
	gm, gok := median(g.gpu)
	if !g.paused {
		if cok && cm >= l.CPUPause || gok && gm >= l.GPUPause {
			g.paused = true
		}
		return g.paused
	}
	cpuCool := !cok || cm <= l.CPUResume
	gpuCool := !gok || gm <= l.GPUResume
	if cpuCool && gpuCool {
		g.paused = false
	}
	return g.paused
}

// Paused reports the last decision.
func (g *ThermalGuard) Paused() bool { return g.paused }

// Medians are the current medians (ok false: not enough readings).
func (g *ThermalGuard) Medians() (cpu float64, cpuOK bool, gpu float64, gpuOK bool) {
	cpu, cpuOK = median(g.cpu)
	gpu, gpuOK = median(g.gpu)
	return
}
