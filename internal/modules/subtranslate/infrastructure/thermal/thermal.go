// Package thermal reads the machine's temperatures for the subtitle translation's thermal guard:
// the CPU from the kernel's thermal zones (or hwmon) and the GPU from a small file that a
// sidecar next to the language model container writes with nvidia-smi every few seconds (the
// server's container has no access to the GPU). See docs/features/subtitle-translation.md,
// "Thermal guard".
package thermal

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrUnknown: the temperature can't be read.
var ErrUnknown = errors.New("temperature not available")

// Config says where to read.
type Config struct {
	// ThermalDir is the kernel's thermal zones (/sys/class/thermal; a container sees the host's
	// through its read-only /sys, or a mount such as /host/thermal).
	ThermalDir string
	// HwmonDir is the kernel's hwmon sensors (/sys/class/hwmon), the fallback for the CPU.
	HwmonDir string
	// GPUFile holds the GPU temperature in °C on its last line ("" : no GPU reading).
	GPUFile string
	// MaxAge: a GPU file older than this is stale (the sidecar stopped).
	MaxAge time.Duration
	// Now is the clock (nil: time.Now).
	Now func() time.Time
}

// Thermometer implements the application's Thermometer.
type Thermometer struct{ c Config }

// New builds a thermometer.
func New(c Config) *Thermometer {
	if c.ThermalDir == "" {
		c.ThermalDir = "/sys/class/thermal"
	}
	if c.HwmonDir == "" {
		c.HwmonDir = "/sys/class/hwmon"
	}
	if c.MaxAge <= 0 {
		c.MaxAge = 30 * time.Second
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return &Thermometer{c: c}
}

func readMilli(path string) (float64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v / 1000, true
}

func readText(path string) string {
	b, _ := os.ReadFile(path)
	return strings.ToLower(strings.TrimSpace(string(b)))
}

// CPU is the package temperature: the thermal zone of type x86_pkg_temp (Intel), else a CPU-like
// zone (cpu, soc, k10temp), else the hottest zone that isn't a battery, ACPI fan or wireless;
// then hwmon's coretemp/k10temp/zenpower.
func (t *Thermometer) CPU() (float64, error) {
	zones, _ := filepath.Glob(filepath.Join(t.c.ThermalDir, "thermal_zone*"))
	var best, anyMax float64
	for _, z := range zones {
		c, ok := readMilli(filepath.Join(z, "temp"))
		if !ok {
			continue
		}
		typ := readText(filepath.Join(z, "type"))
		switch {
		case typ == "x86_pkg_temp":
			return c, nil
		case strings.Contains(typ, "cpu") || strings.Contains(typ, "soc") || strings.Contains(typ, "k10temp"):
			if c > best {
				best = c
			}
		case strings.Contains(typ, "bat") || strings.Contains(typ, "wifi") || strings.Contains(typ, "iwlwifi") || strings.Contains(typ, "pch"):
		default:
			if c > anyMax {
				anyMax = c
			}
		}
	}
	if best > 0 {
		return best, nil
	}
	hw, _ := filepath.Glob(filepath.Join(t.c.HwmonDir, "hwmon*"))
	for _, h := range hw {
		switch readText(filepath.Join(h, "name")) {
		case "coretemp", "k10temp", "zenpower":
			if c, ok := readMilli(filepath.Join(h, "temp1_input")); ok {
				return c, nil
			}
		}
	}
	if anyMax > 0 {
		return anyMax, nil
	}
	return 0, ErrUnknown
}

// GPU reads the last number of GPUFile (°C, as nvidia-smi --query-gpu=temperature.gpu
// --format=csv,noheader,nounits writes it); a file older than MaxAge doesn't count.
func (t *Thermometer) GPU() (float64, error) {
	if t.c.GPUFile == "" {
		return 0, ErrUnknown
	}
	st, err := os.Stat(t.c.GPUFile)
	if err != nil || t.c.Now().Sub(st.ModTime()) > t.c.MaxAge {
		return 0, ErrUnknown
	}
	b, err := os.ReadFile(t.c.GPUFile)
	if err != nil {
		return 0, ErrUnknown
	}
	lines := strings.Fields(string(b))
	if len(lines) == 0 {
		return 0, ErrUnknown
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(lines[len(lines)-1]), 64)
	if err != nil || v <= 0 {
		return 0, ErrUnknown
	}
	return v, nil
}
