// Package thermal is the machine's temperatures for whatever must not run it too hot (#100, plan
// §4.4): the sensor reader (sensors.go: the CPU from the kernel, the GPU from a file the sidecar
// next to the language model container writes with nvidia-smi), one cached reader the modules
// share (shared.go: the sensors are read once per interval, whoever asks), and the guard that
// decides from the median of the last readings with a gap between stopping and resuming
// (guard.go). Each module keeps its own limits: subtitle translation pauses at 82/80 °C, video
// conversion stops taking new work at 85/82 °C. Moved from the subtitle translation module
// (subtranslate/domain/thermal.go and subtranslate/infrastructure/thermal) for #100.
package thermal

import "sort"

// Limits are when work pauses and resumes (°C); each module has its own.
type Limits struct {
	CPUPause  float64
	GPUPause  float64
	CPUResume float64
	GPUResume float64
}

// Samples is how many readings the median takes (one every 5 s): a single CPU reading
// jumps 15–25 °C for less than 5 s, even when idle, so one reading never decides anything.
const Samples = 3

// Guard decides whether work pauses because the machine runs hot, from the
// median of the last readings of each sensor, with a gap between pausing and resuming. A sensor
// that can't be read doesn't take part, and its history is dropped: with no valid data nothing
// pauses (and a pause in progress ends).
type Guard struct {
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
	if len(s) > Samples {
		s = s[len(s)-Samples:]
	}
	return s
}

// median of the readings; ok false until there are Samples of them.
func median(s []float64) (float64, bool) {
	if len(s) < Samples {
		return 0, false
	}
	c := append([]float64(nil), s...)
	sort.Float64s(c)
	return c[len(c)/2], true
}

// Add records a reading of each sensor and returns whether the work is paused now.
func (g *Guard) Add(cpu, gpu Reading, l Limits) bool {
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
func (g *Guard) Paused() bool { return g.paused }

// Medians are the current medians (ok false: not enough readings).
func (g *Guard) Medians() (cpu float64, cpuOK bool, gpu float64, gpuOK bool) {
	cpu, cpuOK = median(g.cpu)
	gpu, gpuOK = median(g.gpu)
	return
}
