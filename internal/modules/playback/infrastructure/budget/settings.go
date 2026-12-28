package budget

import (
	"seanime/internal/database/models"
	"seanime/internal/modules/playback/application/playbacksession"
)

// LimitsFrom reads the conversion settings (nil fields: the defaults).
func LimitsFrom(s *models.MediastreamSettings) Limits {
	l := Limits{MaxConversions: DefaultMaxConversions, Heat: DefaultHeat()}
	if s == nil {
		return l
	}
	if s.MaxSimultaneousConversions != nil {
		l.MaxConversions = *s.MaxSimultaneousConversions
	}
	set := func(dst *float64, v *int) {
		if v != nil {
			*dst = float64(*v)
		}
	}
	set(&l.Heat.CPUPause, s.ConversionCPUPause)
	set(&l.Heat.GPUPause, s.ConversionGPUPause)
	set(&l.Heat.CPUResume, s.ConversionCPUResume)
	set(&l.Heat.GPUResume, s.ConversionGPUResume)
	return l
}

// ValidateSettings checks the conversion settings an admin saves
// (playbacksession.ConversionSettings.Validate).
func ValidateSettings(s *models.MediastreamSettings) error {
	if s == nil {
		return nil
	}
	return SettingsOf(s).Validate()
}

// SettingsOf maps the stored settings to the use case's.
func SettingsOf(s *models.MediastreamSettings) playbacksession.ConversionSettings {
	return playbacksession.ConversionSettings{
		MaxSimultaneousConversions: s.MaxSimultaneousConversions,
		CPUPause:                   s.ConversionCPUPause, GPUPause: s.ConversionGPUPause,
		CPUResume: s.ConversionCPUResume, GPUResume: s.ConversionGPUResume,
	}
}
