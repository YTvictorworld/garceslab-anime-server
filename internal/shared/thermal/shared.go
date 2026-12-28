package thermal

import (
	"sync"
	"time"
)

// Sensors is what a Shared reader reads (a *Thermometer, or a fake in tests).
type Sensors interface {
	CPU() (float64, error)
	GPU() (float64, error)
}

// Shared reads the sensors at most once per interval, whoever asks: subtitle translation and
// video conversion each run their own guard on the same readings, and the sensors (a sysfs
// walk and a file read) are read once. It is safe for concurrent use.
type Shared struct {
	sensors  Sensors
	interval time.Duration
	now      func() time.Time

	mu       sync.Mutex
	at       time.Time
	cpu, gpu Reading
	seq      uint64
}

// NewShared reads sensors at most once per interval (0: 4 s, under the guards' 5 s step).
func NewShared(sensors Sensors, interval time.Duration, now func() time.Time) *Shared {
	if interval <= 0 {
		interval = 4 * time.Second
	}
	if now == nil {
		now = time.Now
	}
	return &Shared{sensors: sensors, interval: interval, now: now}
}

// Read returns the latest reading of each sensor (reading them again when the last one is older
// than the interval) and its sequence number, which changes only with a new reading.
func (s *Shared) Read() (cpu, gpu Reading, seq uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.seq == 0 || now.Sub(s.at) >= s.interval {
		s.cpu, s.gpu = toReading(s.sensors.CPU()), toReading(s.sensors.GPU())
		s.at = now
		s.seq++
	}
	return s.cpu, s.gpu, s.seq
}

// CPU and GPU give the latest readings in the sensors' own form, so a Shared can stand where a
// Thermometer was.
func (s *Shared) CPU() (float64, error) {
	c, _, _ := s.Read()
	if !c.OK {
		return 0, ErrUnknown
	}
	return c.C, nil
}

func (s *Shared) GPU() (float64, error) {
	_, g, _ := s.Read()
	if !g.OK {
		return 0, ErrUnknown
	}
	return g.C, nil
}

// toReading keeps a plausible temperature only (a sensor that answers 0 or 200 °C is broken).
func toReading(c float64, err error) Reading {
	if err != nil || c <= 0 || c > 150 {
		return Reading{}
	}
	return Reading{C: c, OK: true}
}
