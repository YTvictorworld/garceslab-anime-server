package settings

// Garceslab Anime (#393): the player preferences the TV and the web share. Four settings are kept
// once per profile and apply on every device: the subtitle languages, the audio languages,
// "Skip filler and recaps" and the time zone. Everything else stays per device (tv, web).
//
// Compatibility with the clients written before the shared section (docs/features/profiles.md,
// "Shared player preferences"):
//
//   - Reading: a field missing from `shared` is taken from the device sections. Both apps seeded
//     a profile with their whole snapshot, defaults included, so when the TV's and the web's
//     copies disagree a copy equal to a default (player_shared_defaults.go) doesn't beat a real
//     choice on the other device; between two real choices the TV's wins (the stored data has
//     no per-device time, and it is the copy the auto-select and the translation already used).
//   - The TV section carries a copy of the shared values once the profile has one (a TV app
//     synced it), so a TV app that reads only `tv` sees them. None is made up for a profile
//     without one: a TV app then sends its own values as its first copy, where its defaults
//     don't replace real shared values and its real choices replace shared defaults.
//   - Writing: `shared` wins. After its first copy, a TV app that still writes the field in `tv`
//     changes the shared value when the value differs from it (the TV sends only what changed).
//   - The web section's copies (`videoCore.preferredSubtitleLanguage`,
//     `videoCore.preferredAudioLanguage`, `mediaCore.skipFillerEpisodes`) arrive inside whole
//     objects from browser tabs opened before the update, so they count only when the saved web
//     copy has that field, still equals the shared value (nothing changed it elsewhere since)
//     and the patch's value differs from it; invalid values are skipped. `web.timeZone` is sent
//     only when the viewer picks a zone, like the TV's fields.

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

// webSharedChanges is what a web patch changes in the shared values: a videoCore/mediaCore copy
// only when the saved web copy (saved) has the field, still equals the shared value (before) and
// the patch's value differs from it and is valid; web.timeZone whenever it is sent.
func webSharedChanges(in *WebPlayerPrefs, saved, before SharedPlayerPrefs) SharedPlayerPrefs {
	var out SharedPlayerPrefs
	counts := func(v, saved, before *string) bool {
		return v != nil && saved != nil && before != nil && *saved == *before && *v != *saved && checkString("", v) == nil
	}
	if len(in.VideoCore) > 0 {
		vc := rawObject(in.VideoCore)
		if v := stringIn(vc, webSubtitleLanguagesKey); counts(v, saved.PreferredSubtitleLanguages, before.PreferredSubtitleLanguages) {
			out.PreferredSubtitleLanguages = v
		}
		if v := stringIn(vc, webAudioLanguagesKey); counts(v, saved.PreferredAudioLanguages, before.PreferredAudioLanguages) {
			out.PreferredAudioLanguages = v
		}
	}
	if len(in.MediaCore) > 0 {
		v, sv, bv := boolIn(rawObject(in.MediaCore), webSkipFillerKey), saved.SkipFillerEpisodes, before.SkipFillerEpisodes
		if v != nil && sv != nil && bv != nil && *sv == *bv && *v != *sv {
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

// resolveShared completes p.Shared from the device sections and copies it into p.TV.
func (p *PlayerPrefs) resolveShared() {
	var sh SharedPlayerPrefs
	if p.Shared != nil {
		sh = *p.Shared
	}
	tv, web := validShared(tvShared(p.TV)), validShared(webShared(p.Web))
	if sh.PreferredSubtitleLanguages == nil {
		sh.PreferredSubtitleLanguages = resolveCopy(tv.PreferredSubtitleLanguages, web.PreferredSubtitleLanguages, isDefaultSubtitleLanguages)
	}
	if sh.PreferredAudioLanguages == nil {
		sh.PreferredAudioLanguages = resolveCopy(tv.PreferredAudioLanguages, web.PreferredAudioLanguages, isDefaultAudioLanguages)
	}
	if sh.SkipFillerEpisodes == nil {
		sh.SkipFillerEpisodes = resolveCopy(tv.SkipFillerEpisodes, web.SkipFillerEpisodes, isDefaultSkipFiller)
	}
	if sh.TimeZone == nil {
		sh.TimeZone = resolveCopy(tv.TimeZone, web.TimeZone, isDefaultTimeZone)
	}
	p.setShared(sh)
}

// resolveCopy chooses between the TV's and the web's copy of one setting: the one there is; when
// they disagree, a real choice over a default, else the TV's.
func resolveCopy[T comparable](tv, web *T, isDefault func(T) bool) *T {
	switch {
	case tv == nil:
		return web
	case web == nil || *tv == *web:
		return tv
	case isDefault(*tv) && !isDefault(*web):
		return web
	default:
		return tv
	}
}

// validShared drops the values that would not pass validation (a device copy that can't be a
// shared value is skipped rather than lock the profile out).
func validShared(s SharedPlayerPrefs) SharedPlayerPrefs {
	if checkString("", s.PreferredSubtitleLanguages) != nil {
		s.PreferredSubtitleLanguages = nil
	}
	if checkString("", s.PreferredAudioLanguages) != nil {
		s.PreferredAudioLanguages = nil
	}
	if checkTimeZone("", s.TimeZone) != nil {
		s.TimeZone = nil
	}
	return s
}

// setShared stores sh (nil when empty) and copies its values into the TV section when there is
// one, so a TV app that reads only `tv` sees the shared values. A profile without a TV section
// gets none: a TV app joining it sends its own values as its first copy (sharedPatch.apply).
func (p *PlayerPrefs) setShared(sh SharedPlayerPrefs) {
	if sh.isEmpty() {
		p.Shared = nil
		return
	}
	p.Shared = &sh
	if p.TV == nil {
		return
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
	// tvFirstCopy: the profile's TV section had no shared values before this patch, so the TV
	// app is sending its whole snapshot (defaults included) as its first copy.
	tvFirstCopy bool
	web         SharedPlayerPrefs
}

// apply updates p's shared values. before is the resolved shared section before the patch.
// Precedence: `shared` > the TV's copy > the web's copy. A TV value counts when it differs from
// before; in the TV's first copy, only when before is missing, or a default the TV's value is a
// real choice over. The web's values are already filtered (webSharedChanges).
func (sp *sharedPatch) apply(p *PlayerPrefs, before SharedPlayerPrefs) {
	if sp.clear {
		// The four settings go back to each device's default: no copy is left to read them from.
		before = SharedPlayerPrefs{}
		p.clearDeviceCopies()
	}
	sh := before
	sh.PreferredSubtitleLanguages = pick(before.PreferredSubtitleLanguages, sp.explicit.PreferredSubtitleLanguages, sp.tv.PreferredSubtitleLanguages, sp.web.PreferredSubtitleLanguages, sp.tvFirstCopy, isDefaultSubtitleLanguages)
	sh.PreferredAudioLanguages = pick(before.PreferredAudioLanguages, sp.explicit.PreferredAudioLanguages, sp.tv.PreferredAudioLanguages, sp.web.PreferredAudioLanguages, sp.tvFirstCopy, isDefaultAudioLanguages)
	sh.SkipFillerEpisodes = pick(before.SkipFillerEpisodes, sp.explicit.SkipFillerEpisodes, sp.tv.SkipFillerEpisodes, sp.web.SkipFillerEpisodes, sp.tvFirstCopy, isDefaultSkipFiller)
	sh.TimeZone = pick(before.TimeZone, sp.explicit.TimeZone, sp.tv.TimeZone, sp.web.TimeZone, sp.tvFirstCopy, isDefaultTimeZone)
	p.setShared(sh)
}

func pick[T comparable](before, explicit, tv, web *T, tvFirstCopy bool, isDefault func(T) bool) *T {
	if explicit != nil {
		return explicit
	}
	if tv != nil && (before == nil || *tv != *before) {
		if !tvFirstCopy || before == nil || (isDefault(*before) && !isDefault(*tv)) {
			return tv
		}
	}
	if web != nil && (before == nil || *web != *before) {
		return web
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
