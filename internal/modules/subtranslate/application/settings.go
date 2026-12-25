package application

import (
	"strings"

	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/translate"
)

// DefaultURL is where the GPU container answers on the compose project's network.
const DefaultURL = "http://garceslab-llm:8080/v1"

// DefaultSettings are the server settings before the first save (the maintainer's answers:
// Latin American Spanish, honorifics kept, simple signs only, wait up to 10 s, prepare the next
// episode, never delete).
func DefaultSettings() StoredSettings {
	return StoredSettings{Settings: subtranslate.Settings{
		Enabled:          false,
		URL:              DefaultURL,
		Models:           map[string]string{translate.PresetBalanced: translate.PresetBalanced, translate.PresetQuality: translate.PresetQuality},
		DefaultPreset:    translate.PresetBalanced,
		DefaultTarget:    "es-419",
		Honorifics:       translate.HonorificsKeep,
		Signs:            string(domain.SignsSimple),
		MaxWaitSec:       10,
		GapFallback:      "source",
		SourceLanguages:  domain.DefaultSourceOrder(),
		PrepareNext:      true,
		AiringQueue:      true,
		AutoSync:         false,
		MaxLiveJobs:      3,
		Slots:            1, // a 4 GB GPU runs one request at a time (-np 1)
		ContextTokens:    DefaultContextTokens,
		ThermalCPUPause:  82,
		ThermalGPUPause:  80,
		ThermalCPUResume: 70,
		ThermalGPUResume: 65,
		AllowScan:        false,
	}}
}

// Normalize fills missing values and clamps the numbers to their ranges.
func (s StoredSettings) Normalize() StoredSettings {
	d := DefaultSettings()
	if strings.TrimSpace(s.URL) == "" {
		s.URL = d.URL
	}
	if s.Models == nil {
		s.Models = d.Models
	}
	if _, err := translate.PresetByName(s.DefaultPreset); err != nil || s.DefaultPreset == "" {
		s.DefaultPreset = d.DefaultPreset
	}
	if !strings.EqualFold(s.DefaultTarget, "es-ES") {
		s.DefaultTarget = "es-419"
	} else {
		s.DefaultTarget = "es-ES"
	}
	if s.Honorifics != translate.HonorificsAdapt {
		s.Honorifics = translate.HonorificsKeep
	}
	switch domain.SignsMode(s.Signs) {
	case domain.SignsNone, domain.SignsSimple, domain.SignsAll:
	default:
		s.Signs = d.Signs
	}
	if s.GapFallback != "none" {
		s.GapFallback = "source"
	}
	if s.MaxWaitSec < 5 {
		s.MaxWaitSec = 5
	}
	if s.MaxWaitSec > 10 {
		s.MaxWaitSec = 10
	}
	if len(s.SourceLanguages) == 0 {
		s.SourceLanguages = d.SourceLanguages
	}
	r := domain.RetentionPolicy{Days: s.RetentionDays}.Normalized()
	s.RetentionDays = r.Days
	if s.MaxSizeMB < 0 {
		s.MaxSizeMB = 0
	}
	if s.MaxLiveJobs < 1 {
		s.MaxLiveJobs = d.MaxLiveJobs
	}
	if s.Slots < 1 {
		s.Slots = 1
	}
	if s.Slots > 4 {
		s.Slots = 4
	}
	d0 := DefaultSettings()
	if s.ThermalCPUPause <= 0 || s.ThermalCPUPause > 105 {
		s.ThermalCPUPause = d0.ThermalCPUPause
	}
	if s.ThermalGPUPause <= 0 || s.ThermalGPUPause > 100 {
		s.ThermalGPUPause = d0.ThermalGPUPause
	}
	if s.ThermalCPUResume <= 0 || s.ThermalCPUResume >= s.ThermalCPUPause {
		s.ThermalCPUResume = min(d0.ThermalCPUResume, s.ThermalCPUPause-5)
	}
	if s.ThermalGPUResume <= 0 || s.ThermalGPUResume >= s.ThermalGPUPause {
		s.ThermalGPUResume = min(d0.ThermalGPUResume, s.ThermalGPUPause-5)
	}
	if s.BatchPauseSec < 0 {
		s.BatchPauseSec = 0
	}
	if s.BatchPauseSec > 60 {
		s.BatchPauseSec = 60
	}
	if s.ContextTokens < 2048 {
		s.ContextTokens = DefaultContextTokens
	}
	if s.ContextTokens > 131072 {
		s.ContextTokens = 131072
	}
	if s.NightFrom < 0 || s.NightFrom > 23 {
		s.NightFrom = 0
	}
	if s.NightTo < 0 || s.NightTo > 23 {
		s.NightTo = 0
	}
	s.APIKeyConfigured = s.APIKey != ""
	return s
}

// ForClient is the settings without the API key.
func (s StoredSettings) ForClient() subtranslate.Settings {
	out := s.Settings
	out.APIKeyConfigured = s.APIKey != ""
	out.Models = map[string]string{}
	for k, v := range s.Models {
		out.Models[k] = v
	}
	out.SourceLanguages = append([]string(nil), s.SourceLanguages...)
	return out
}

// Apply changes the settings by a patch. A new URL without a new key drops the key: a secret
// is never sent to a destination it wasn't given for (the server's rule for secrets, #288).
func (s StoredSettings) Apply(p subtranslate.SettingsPatch) StoredSettings {
	if p.Enabled != nil {
		s.Enabled = *p.Enabled
	}
	if p.URL != nil && strings.TrimSpace(*p.URL) != s.URL {
		s.URL = strings.TrimSpace(*p.URL)
		if p.APIKey == nil {
			s.APIKey = ""
		}
	}
	if p.APIKey != nil {
		s.APIKey = strings.TrimSpace(*p.APIKey)
	}
	if p.Models != nil {
		s.Models = map[string]string{}
		for k, v := range *p.Models {
			if _, err := translate.PresetByName(k); err == nil {
				s.Models[k] = strings.TrimSpace(v)
			}
		}
	}
	if p.DefaultPreset != nil {
		s.DefaultPreset = *p.DefaultPreset
	}
	if p.DefaultTarget != nil {
		s.DefaultTarget = *p.DefaultTarget
	}
	if p.Honorifics != nil {
		s.Honorifics = *p.Honorifics
	}
	if p.Signs != nil {
		s.Signs = *p.Signs
	}
	if p.MaxWaitSec != nil {
		s.MaxWaitSec = *p.MaxWaitSec
	}
	if p.GapFallback != nil {
		s.GapFallback = *p.GapFallback
	}
	if p.SourceLanguages != nil {
		var langs []string
		for _, l := range *p.SourceLanguages {
			if k := strings.ToLower(strings.TrimSpace(l)); k != "" {
				langs = append(langs, k)
			}
		}
		s.SourceLanguages = langs
	}
	if p.PrepareNext != nil {
		s.PrepareNext = *p.PrepareNext
	}
	if p.AiringQueue != nil {
		s.AiringQueue = *p.AiringQueue
	}
	if p.AutoSync != nil {
		s.AutoSync = *p.AutoSync
	}
	if p.RetentionDays != nil {
		s.RetentionDays = *p.RetentionDays
	}
	if p.MaxSizeMB != nil {
		s.MaxSizeMB = *p.MaxSizeMB
	}
	if p.MaxLiveJobs != nil {
		s.MaxLiveJobs = *p.MaxLiveJobs
	}
	if p.Slots != nil {
		s.Slots = *p.Slots
	}
	if p.ContextTokens != nil {
		s.ContextTokens = *p.ContextTokens
	}
	if p.ThermalCPUPause != nil {
		s.ThermalCPUPause = *p.ThermalCPUPause
	}
	if p.ThermalGPUPause != nil {
		s.ThermalGPUPause = *p.ThermalGPUPause
	}
	if p.ThermalCPUResume != nil {
		s.ThermalCPUResume = *p.ThermalCPUResume
	}
	if p.ThermalGPUResume != nil {
		s.ThermalGPUResume = *p.ThermalGPUResume
	}
	if p.BatchPauseSec != nil {
		s.BatchPauseSec = *p.BatchPauseSec
	}
	if p.AllowScan != nil {
		s.AllowScan = *p.AllowScan
	}
	if p.NightFrom != nil {
		s.NightFrom = *p.NightFrom
	}
	if p.NightTo != nil {
		s.NightTo = *p.NightTo
	}
	return s.Normalize()
}

// ModelFor is the model name of a preset on the LLM server (llama-swap's name).
func (s StoredSettings) ModelFor(preset string) string {
	if m := strings.TrimSpace(s.Models[preset]); m != "" {
		return m
	}
	return preset
}

// ResolvePrefs applies the server defaults to a profile's raw values. Automatic translation is
// on by default (A3.2).
func ResolvePrefs(v PrefsValues, s StoredSettings) ProfilePrefs {
	// The variant, the quality, the gap display and timing correction come from the server
	// (the owner's decision: a profile only switches automatic translation on or off).
	p := ProfilePrefs{AutoTranslate: true, Target: s.DefaultTarget, Preset: s.DefaultPreset, GapFallback: s.GapFallback, AutoSync: s.AutoSync}
	if v.AutoTranslate != nil {
		p.AutoTranslate = *v.AutoTranslate
	}
	if v.AutoSkipOpening != nil {
		p.AutoSkipOpening = *v.AutoSkipOpening
	}
	for _, l := range strings.Split(v.IgnoredLabels, ",") {
		if l = strings.ToLower(strings.TrimSpace(l)); l != "" {
			p.IgnoredLabels = append(p.IgnoredLabels, l)
		}
	}
	for _, l := range strings.Split(v.SubtitleLanguages, ",") {
		if l = strings.TrimSpace(l); l != "" {
			p.SubtitleLanguages = append(p.SubtitleLanguages, l)
		}
	}
	return p
}
