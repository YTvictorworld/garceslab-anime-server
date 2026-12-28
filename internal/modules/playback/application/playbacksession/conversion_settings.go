package playbacksession

import "fmt"

// ConversionSettings are the admin's video conversion settings (nil: the default).
type ConversionSettings struct {
	MaxSimultaneousConversions *int
	CPUPause, GPUPause         *int
	CPUResume, GPUResume       *int
}

// The defaults and bounds of the conversion settings (plan #100 §4.4).
const (
	DefaultMaxConversions = 2
	MaxConversionsLimit   = 32
	DefaultCPUPause       = 85
	DefaultGPUPause       = 82
	DefaultCPUResume      = 75
	DefaultGPUResume      = 72
)

// Validate checks settings an admin saves: a limit from 0 (conversion off) to
// MaxConversionsLimit, temperatures from 40 to 105 °C, each resume temperature under its pause
// temperature. The errors are plain words for the settings page.
func (c ConversionSettings) Validate() error {
	if v := c.MaxSimultaneousConversions; v != nil && (*v < 0 || *v > MaxConversionsLimit) {
		return fmt.Errorf("the number of simultaneous conversions must be between 0 and %d", MaxConversionsLimit)
	}
	for _, v := range []*int{c.CPUPause, c.GPUPause, c.CPUResume, c.GPUResume} {
		if v != nil && (*v < 40 || *v > 105) {
			return fmt.Errorf("conversion temperatures must be between 40 and 105 °C")
		}
	}
	val := func(v *int, def int) int {
		if v == nil {
			return def
		}
		return *v
	}
	if val(c.CPUResume, DefaultCPUResume) >= val(c.CPUPause, DefaultCPUPause) ||
		val(c.GPUResume, DefaultGPUResume) >= val(c.GPUPause, DefaultGPUPause) {
		return fmt.Errorf("the temperature at which conversions start again must be under the one at which they stop")
	}
	return nil
}
