package settings

// Garceslab Anime (#393): the player preferences the TV and the web share. Four settings are kept
// once per profile and apply on every device: the subtitle languages, the audio languages,
// "Skip filler and recaps" and the time zone. Everything else stays per device (tv, web).
//
// Compatibility with the clients written before the shared section (docs/features/profiles.md,
// "Shared player preferences"):
//
//   - Reading: a field missing from `shared` is taken from the device sections, the TV's copy
//     first, then the web's (the stored data has no per-device time, and the TV's copy is the one
//     the server's auto-select and subtitle translation already used). The TV section always
//     carries a copy of the shared values, so a TV app that reads only `tv` sees them.
//   - Writing: `shared` wins. A TV app that still writes the field in `tv` changes the shared
//     value when the value differs from the shared one (the TV sends only what changed). The web
//     section's copies (`videoCore.preferredSubtitleLanguage`, `videoCore.preferredAudioLanguage`,
//     `mediaCore.skipFillerEpisodes`) arrive inside whole objects, so they count only when the
//     saved web copy has that field and the value differs from it (a browser tab opened before
//     the update that changes something else resends its old value unchanged); `web.timeZone` is
//     sent only when it changes, like the TV's fields.

import (
	"encoding/json"
)

// SharedPlayerPrefs are the player preferences of a profile that apply on the TV and the web.
// Every field is optional: nil = not saved yet (the device's own value or default). The names and
// formats are the TV's: PreferredSubtitleLanguages and PreferredAudioLanguages are comma-separated
// language lists in order of preference ("es-419,spa,es,eng"); SkipFillerEpisodes makes "next
// episode" jump over filler and recap episodes; TimeZone is an IANA name ("America/Santo_Domingo")
// or "" for automatic, the device's own zone.
type SharedPlayerPrefs struct {
	PreferredSubtitleLanguages *string `json:"preferredSubtitleLanguages,omitempty"`
	PreferredAudioLanguages    *string `json:"preferredAudioLanguages,omitempty"`
	SkipFillerEpisodes         *bool   `json:"skipFillerEpisodes,omitempty"`
	TimeZone                   *string `json:"timeZone,omitempty"`
}

// The web section's own copies of the shared values (the web player's setting names).
const (
	webSubtitleLanguagesKey = "preferredSubtitleLanguage" // in web.videoCore
	webAudioLanguagesKey    = "preferredAudioLanguage"    // in web.videoCore
	webSkipFillerKey        = "skipFillerEpisodes"        // in web.mediaCore
)

func (s *SharedPlayerPrefs) isEmpty() bool {
	return s == nil || (s.PreferredSubtitleLanguages == nil && s.PreferredAudioLanguages == nil &&
		s.SkipFillerEpisodes == nil && s.TimeZone == nil)
}

func (s *SharedPlayerPrefs) validate() error {
	if s == nil {
		return nil
	}
	for _, err := range []error{
		checkString("shared.preferredSubtitleLanguages", s.PreferredSubtitleLanguages),
		checkString("shared.preferredAudioLanguages", s.PreferredAudioLanguages),
		checkTimeZone("shared.timeZone", s.TimeZone),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

// fillMissing sets the fields of s that are nil from src, valid values only (a device copy that
// would not pass validation is skipped rather than lock the profile out).
func (s *SharedPlayerPrefs) fillMissing(src SharedPlayerPrefs) {
	if s.PreferredSubtitleLanguages == nil && checkString("", src.PreferredSubtitleLanguages) == nil {
		s.PreferredSubtitleLanguages = src.PreferredSubtitleLanguages
	}
	if s.PreferredAudioLanguages == nil && checkString("", src.PreferredAudioLanguages) == nil {
		s.PreferredAudioLanguages = src.PreferredAudioLanguages
	}
	if s.SkipFillerEpisodes == nil {
		s.SkipFillerEpisodes = src.SkipFillerEpisodes
	}
	if s.TimeZone == nil && checkTimeZone("", src.TimeZone) == nil {
		s.TimeZone = src.TimeZone
	}
}

func tvShared(t *TVPlayerPrefs) SharedPlayerPrefs {
	if t == nil {
		return SharedPlayerPrefs{}
	}
	return SharedPlayerPrefs{
		PreferredSubtitleLanguages: t.PreferredSubtitleLanguages,
		PreferredAudioLanguages:    t.PreferredAudioLanguages,
		SkipFillerEpisodes:         t.SkipFillerEpisodes,
		TimeZone:                   t.TimeZone,
	}
}

// webShared reads the web section's own copies of the shared values.
func webShared(w *WebPlayerPrefs) SharedPlayerPrefs {
	if w == nil {
		return SharedPlayerPrefs{}
	}
	vc, mc := rawObject(w.VideoCore), rawObject(w.MediaCore)
	return SharedPlayerPrefs{
		PreferredSubtitleLanguages: stringIn(vc, webSubtitleLanguagesKey),
		PreferredAudioLanguages:    stringIn(vc, webAudioLanguagesKey),
		SkipFillerEpisodes:         boolIn(mc, webSkipFillerKey),
		TimeZone:                   w.TimeZone,
	}
}

// webSharedChanges is what a web patch changes in the shared values: the videoCore/mediaCore
// copies only when the saved copy (saved) has the field and the patch's value differs from it,
// web.timeZone whenever it is sent.
func webSharedChanges(in *WebPlayerPrefs, saved SharedPlayerPrefs) SharedPlayerPrefs {
	var out SharedPlayerPrefs
	if len(in.VideoCore) > 0 {
		vc := rawObject(in.VideoCore)
		if v := stringIn(vc, webSubtitleLanguagesKey); v != nil && saved.PreferredSubtitleLanguages != nil && *v != *saved.PreferredSubtitleLanguages {
			out.PreferredSubtitleLanguages = v
		}
		if v := stringIn(vc, webAudioLanguagesKey); v != nil && saved.PreferredAudioLanguages != nil && *v != *saved.PreferredAudioLanguages {
			out.PreferredAudioLanguages = v
		}
	}
	if len(in.MediaCore) > 0 {
		if v := boolIn(rawObject(in.MediaCore), webSkipFillerKey); v != nil && saved.SkipFillerEpisodes != nil && *v != *saved.SkipFillerEpisodes {
			out.SkipFillerEpisodes = v
		}
	}
	out.TimeZone = in.TimeZone
	return out
}

// Resolved returns a copy of p with the shared section complete (the fields missing from it taken
// from the device sections) and copied into the TV section. The settings store returns resolved
// preferences already; readers that can get them from elsewhere (tests, adapters) call this.
func (p *PlayerPrefs) Resolved() *PlayerPrefs {
	next := p.clonePrefs()
	next.resolveShared()
	return next
}

// resolveShared completes p.Shared from the device sections (TV first) and copies it into p.TV.
func (p *PlayerPrefs) resolveShared() {
	var sh SharedPlayerPrefs
	if p.Shared != nil {
		sh = *p.Shared
	}
	sh.fillMissing(tvShared(p.TV))
	sh.fillMissing(webShared(p.Web))
	p.setShared(sh)
}

// setShared stores sh (nil when empty) and copies its values into the TV section, so a TV app
// that reads only `tv` sees the shared values.
func (p *PlayerPrefs) setShared(sh SharedPlayerPrefs) {
	if sh.isEmpty() {
		p.Shared = nil
		return
	}
	p.Shared = &sh
	if p.TV == nil {
		p.TV = &TVPlayerPrefs{}
	}
	if sh.PreferredSubtitleLanguages != nil {
		p.TV.PreferredSubtitleLanguages = sh.PreferredSubtitleLanguages
	}
	if sh.PreferredAudioLanguages != nil {
		p.TV.PreferredAudioLanguages = sh.PreferredAudioLanguages
	}
	if sh.SkipFillerEpisodes != nil {
		p.TV.SkipFillerEpisodes = sh.SkipFillerEpisodes
	}
	if sh.TimeZone != nil {
		p.TV.TimeZone = sh.TimeZone
	}
}

// sharedPatch is what one PATCH sends for the shared values, from each section.
type sharedPatch struct {
	clear    bool // "shared": null
	explicit SharedPlayerPrefs
	tv       SharedPlayerPrefs
	web      SharedPlayerPrefs
}

// apply updates p's shared values. before is the resolved shared section before the patch.
// Precedence: `shared` > the TV's copy > the web's copy; a device copy counts only when it differs
// from before (it was changed on that device).
func (sp *sharedPatch) apply(p *PlayerPrefs, before SharedPlayerPrefs) {
	if sp.clear {
		// The four settings go back to each device's default: no copy is left to read them from.
		before = SharedPlayerPrefs{}
		p.clearDeviceCopies()
	}
	sh := before
	sh.PreferredSubtitleLanguages = pickString(before.PreferredSubtitleLanguages, sp.explicit.PreferredSubtitleLanguages, sp.tv.PreferredSubtitleLanguages, sp.web.PreferredSubtitleLanguages)
	sh.PreferredAudioLanguages = pickString(before.PreferredAudioLanguages, sp.explicit.PreferredAudioLanguages, sp.tv.PreferredAudioLanguages, sp.web.PreferredAudioLanguages)
	sh.SkipFillerEpisodes = pickBool(before.SkipFillerEpisodes, sp.explicit.SkipFillerEpisodes, sp.tv.SkipFillerEpisodes, sp.web.SkipFillerEpisodes)
	sh.TimeZone = pickString(before.TimeZone, sp.explicit.TimeZone, sp.tv.TimeZone, sp.web.TimeZone)
	p.setShared(sh)
}

func pickString(before, explicit *string, devices ...*string) *string {
	if explicit != nil {
		return explicit
	}
	for _, v := range devices {
		if v != nil && (before == nil || *v != *before) {
			return v
		}
	}
	return before
}

func pickBool(before, explicit *bool, devices ...*bool) *bool {
	if explicit != nil {
		return explicit
	}
	for _, v := range devices {
		if v != nil && (before == nil || *v != *before) {
			return v
		}
	}
	return before
}

// clearDeviceCopies removes the shared values from the device sections.
func (p *PlayerPrefs) clearDeviceCopies() {
	if t := p.TV; t != nil {
		t.PreferredSubtitleLanguages = nil
		t.PreferredAudioLanguages = nil
		t.SkipFillerEpisodes = nil
		t.TimeZone = nil
	}
	if w := p.Web; w != nil {
		w.VideoCore = withoutKeys(w.VideoCore, webSubtitleLanguagesKey, webAudioLanguagesKey)
		w.MediaCore = withoutKeys(w.MediaCore, webSkipFillerKey)
		w.TimeZone = nil
	}
}

// rawObject decodes a JSON object (nil when raw is empty or not an object).
func rawObject(raw json.RawMessage) map[string]json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil
	}
	return obj
}

func stringIn(obj map[string]json.RawMessage, key string) *string {
	raw, ok := obj[key]
	if !ok {
		return nil
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	return &v
}

func boolIn(obj map[string]json.RawMessage, key string) *bool {
	raw, ok := obj[key]
	if !ok {
		return nil
	}
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	return &v
}

// withoutKeys returns the JSON object raw without keys (raw unchanged when it has none of them or
// isn't an object).
func withoutKeys(raw json.RawMessage, keys ...string) json.RawMessage {
	obj := rawObject(raw)
	if obj == nil {
		return raw
	}
	changed := false
	for _, k := range keys {
		if _, ok := obj[k]; ok {
			delete(obj, k)
			changed = true
		}
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}
