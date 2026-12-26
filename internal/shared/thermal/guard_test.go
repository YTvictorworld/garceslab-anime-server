package thermal

import "testing"

func r(c float64) Reading { return Reading{C: c, OK: true} }

var none = Reading{}

func TestGuardIgnoresSpikes(t *testing.T) {
	var g Guard
	l := translationLimits()
	// One reading of 95 °C between two of 60 °C (the CPU sensor's spikes) never pauses.
	for _, c := range []float64{60, 95, 60, 61, 97, 60} {
		if g.Add(r(c), r(55), l) {
			t.Fatalf("a spike of %v paused", c)
		}
	}
	// Two readings over the limit out of three do.
	g.Add(r(85), r(55), l)
	if !g.Add(r(86), r(55), l) {
		t.Fatal("a median of 85 °C pauses")
	}
}

func TestGuardHysteresis(t *testing.T) {
	var g Guard
	l := translationLimits()
	for i := 0; i < 3; i++ {
		g.Add(r(60), r(81), l)
	}
	if !g.Paused() {
		t.Fatal("GPU at 81 °C pauses")
	}
	for i := 0; i < 3; i++ {
		g.Add(r(60), r(70), l)
	}
	if !g.Paused() {
		t.Fatal("70 °C is under the pause limit but over the resume one: still paused")
	}
	for i := 0; i < 3; i++ {
		g.Add(r(60), r(65), l)
	}
	if g.Paused() {
		t.Fatal("resumes at 65 °C")
	}
	for i := 0; i < 3; i++ {
		g.Add(r(82), none, l)
	}
	if !g.Paused() {
		t.Fatal("CPU at 82 °C pauses")
	}
	for i := 0; i < 3; i++ {
		g.Add(r(71), none, l)
	}
	if !g.Paused() {
		t.Fatal("the CPU must reach 70 °C")
	}
	g.Add(r(70), none, l)
	g.Add(r(69), none, l)
	if g.Paused() {
		t.Fatal("resumes when the CPU median is 70 °C or less (the GPU can't be read)")
	}
}

func TestGuardWithoutSensors(t *testing.T) {
	var g Guard
	for i := 0; i < 10; i++ {
		if g.Add(none, none, translationLimits()) {
			t.Fatal("no readings, no pause")
		}
	}
	if _, ok, _, gok := g.Medians(); ok || gok {
		t.Fatal("no medians without readings")
	}
}

// Review: a sensor that stops answering during a pause must not hold it (nor show its last value).
func TestThermalSensorLostDuringAPause(t *testing.T) {
	var g Guard
	l := translationLimits()
	for i := 0; i < 3; i++ {
		g.Add(r(60), r(85), l)
	}
	if !g.Paused() {
		t.Fatal("paused at 85 °C")
	}
	g.Add(r(60), none, l)
	if _, _, _, gok := g.Medians(); gok {
		t.Fatal("the GPU is unknown once it can't be read")
	}
	if g.Paused() {
		t.Fatal("the CPU is cool and the GPU unknown: resume")
	}
	var h Guard
	for i := 0; i < 3; i++ {
		h.Add(r(90), none, l)
	}
	for i := 0; i < 1000; i++ {
		h.Add(none, none, l)
	}
	if h.Paused() {
		t.Fatal("no valid data: no pause")
	}
}

// translationLimits are subtitle translation's defaults, the limits these tests were written with.
func translationLimits() Limits {
	return Limits{CPUPause: 82, GPUPause: 80, CPUResume: 70, GPUResume: 65}
}
