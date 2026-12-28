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
//   - The TV section stores only what the TV app sent. When the preferences are read
//     (Resolved), a profile that has a TV section gets the shared values copied into it, so a
//     TV app that reads only `tv` sees them. None is made up for a profile without one.
//   - Writing: `shared` wins. A TV app's first copy of a field (the profile's TV section has no
//     value of its own for it yet; the app sends its whole snapshot, defaults included, split
//     over two requests) replaces the shared value only when it ranks higher (a real choice over
//     a default, the current default over a previous one). After that, a value the TV writes
//     changes the shared value when it differs from it (the TV sends only what changed).
//   - The web section's copies (`videoCore.preferredSubtitleLanguage`,
//     `videoCore.preferredAudioLanguage`, `mediaCore.skipFillerEpisodes`) arrive inside whole
//     objects from browser tabs opened before the update, so they count only when the saved web
//     copy has that field, still equals the shared value (nothing changed it elsewhere since)
//     and the patch's value differs from it; invalid values are skipped. `web.timeZone` is sent
//     only when the viewer picks a zone, like the TV's fields.

import (
	"encoding/json"
	"slices"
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
// What clients get: the bookkeeping is left out, and a profile without shared values has an
// empty `shared` object (so a client can tell the server has the section).
func (p *PlayerPrefs) Resolved() *PlayerPrefs {
	next := p.clonePrefs()
	next.resolveShared()
	next.copySharedToTV()
	next.internal = playerPrefsInternal{}
	if next.Shared == nil {
		next.Shared = &SharedPlayerPrefs{}
	}
	return next
}

// resolveShared completes p.Shared from the device sections (the stored form: the TV section is
// left as the TV sent it).
func (p *PlayerPrefs) resolveShared() {
	var sh SharedPlayerPrefs
	if p.Shared != nil {
		sh = *p.Shared
	}
	tv, web := validShared(tvShared(p.TV)), validShared(webShared(p.Web))
	var from string
	if sh.PreferredSubtitleLanguages == nil {
		sh.PreferredSubtitleLanguages, from = resolveCopy(tv.PreferredSubtitleLanguages, web.PreferredSubtitleLanguages, rankSubtitleLanguages(originTV), rankSubtitleLanguages(originWeb))
		p.noteOrigin(fieldSubtitleLanguages, from)
	}
	if sh.PreferredAudioLanguages == nil {
		sh.PreferredAudioLanguages, from = resolveCopy(tv.PreferredAudioLanguages, web.PreferredAudioLanguages, rankAudioLanguages(originTV), rankAudioLanguages(originWeb))
		p.noteOrigin(fieldAudioLanguages, from)
	}
	if sh.SkipFillerEpisodes == nil {
		sh.SkipFillerEpisodes, from = resolveCopy(tv.SkipFillerEpisodes, web.SkipFillerEpisodes, rankSkipFiller, rankSkipFiller)
		p.noteOrigin(fieldSkipFiller, from)
	}
	if sh.TimeZone == nil {
		sh.TimeZone, from = resolveCopy(tv.TimeZone, web.TimeZone, rankTimeZone, rankTimeZone)
		p.noteOrigin(fieldTimeZone, from)
	}
	p.setShared(sh)
}

func (p *PlayerPrefs) noteOrigin(field, from string) {
	if from != "" {
		p.internal.setOrigin(field, from)
	}
}

// resolveCopy chooses between the TV's and the web's copy of one setting, each ranked against
// its own device's defaults: the one there is; when they disagree, the higher ranked (a real
// choice over the current default over a previous default), else the TV's. It also says which.
func resolveCopy[T comparable](tv, web *T, rankTV, rankWeb func(T) int) (*T, string) {
	switch {
	case tv == nil && web == nil:
		return nil, ""
	case tv == nil:
		return web, originWeb
	case web == nil || *tv == *web:
		return tv, originTV
	case rankWeb(*web) > rankTV(*tv):
		return web, originWeb
	default:
		return tv, originTV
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

// setShared stores sh (nil when empty).
func (p *PlayerPrefs) setShared(sh SharedPlayerPrefs) {
	if sh.isEmpty() {
		p.Shared = nil
		return
	}
	p.Shared = &sh
}

// copySharedToTV copies the shared values into the TV section when there is one, so a TV app
// that reads only `tv` sees them (only when reading: the stored TV section keeps what the TV
// sent, which is how its first copy of each field is told apart). A profile without a TV section
// gets none: a TV app joining it sends its own values as its first copy (sharedPatch.apply).
func (p *PlayerPrefs) copySharedToTV() {
	sh := p.Shared
	if sh == nil || p.TV == nil {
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
	// tvSeeding: the TV app is sending its first copy; its pending fields are first copies.
	tvSeeding *tvSeeding
	web       SharedPlayerPrefs
}

// apply updates p's shared values. before is the resolved shared section before the patch.
// Precedence: `shared` > the TV's copy > the web's copy. A TV value counts when it differs from
// before; as part of the TV's first copy, only when before is missing or ranks lower (each
// ranked against the defaults of the device it came from). The web's values are already
// filtered (webSharedChanges).
func (sp *sharedPatch) apply(p *PlayerPrefs, before SharedPlayerPrefs) {
	if sp.clear {
		// The four settings go back to each device's default: no copy is left to read them from.
		before = SharedPlayerPrefs{}
		p.clearDeviceCopies()
		p.internal = playerPrefsInternal{}
	}
	origin := func(field string) string { return p.internal.Origins[field] }
	sh := before
	var from string
	sh.PreferredSubtitleLanguages, from = pick(before.PreferredSubtitleLanguages, sp.explicit.PreferredSubtitleLanguages, sp.tv.PreferredSubtitleLanguages, sp.web.PreferredSubtitleLanguages,
		sp.tvSeeding.pending(fieldSubtitleLanguages), rankSubtitleLanguages(originTV), rankSubtitleLanguages(origin(fieldSubtitleLanguages)))
	p.noteOrigin(fieldSubtitleLanguages, from)
	sh.PreferredAudioLanguages, from = pick(before.PreferredAudioLanguages, sp.explicit.PreferredAudioLanguages, sp.tv.PreferredAudioLanguages, sp.web.PreferredAudioLanguages,
		sp.tvSeeding.pending(fieldAudioLanguages), rankAudioLanguages(originTV), rankAudioLanguages(origin(fieldAudioLanguages)))
	p.noteOrigin(fieldAudioLanguages, from)
	sh.SkipFillerEpisodes, from = pick(before.SkipFillerEpisodes, sp.explicit.SkipFillerEpisodes, sp.tv.SkipFillerEpisodes, sp.web.SkipFillerEpisodes,
		sp.tvSeeding.pending(fieldSkipFiller), rankSkipFiller, rankSkipFiller)
	p.noteOrigin(fieldSkipFiller, from)
	sh.TimeZone, from = pick(before.TimeZone, sp.explicit.TimeZone, sp.tv.TimeZone, sp.web.TimeZone,
		sp.tvSeeding.pending(fieldTimeZone), rankTimeZone, rankTimeZone)
	p.noteOrigin(fieldTimeZone, from)
	p.setShared(sh)
}

// pick is one shared value after a patch, and where it came from ("" = unchanged).
func pick[T comparable](before, explicit, tv, web *T, tvFirstCopy bool, rankTV, rankBefore func(T) int) (*T, string) {
	if explicit != nil {
		return explicit, originShared
	}
	if tv != nil && (before == nil || *tv != *before) {
		if !tvFirstCopy || before == nil || rankTV(*tv) > rankBefore(*before) {
			return tv, originTV
		}
	}
	if web != nil && (before == nil || *web != *before) {
		return web, originWeb
	}
	return before, ""
}

// sentFields are the fields s has a value for.
func sentFields(s SharedPlayerPrefs) []string {
	var out []string
	if s.PreferredSubtitleLanguages != nil {
		out = append(out, fieldSubtitleLanguages)
	}
	if s.PreferredAudioLanguages != nil {
		out = append(out, fieldAudioLanguages)
	}
	if s.SkipFillerEpisodes != nil {
		out = append(out, fieldSkipFiller)
	}
	if s.TimeZone != nil {
		out = append(out, fieldTimeZone)
	}
	return out
}

// without is the seeding with the received fields no longer pending (nil when none is left).
func (s *tvSeeding) without(received []string) *tvSeeding {
	if s == nil {
		return nil
	}
	next := &tvSeeding{Since: s.Since}
	for _, f := range s.Pending {
		if !slices.Contains(received, f) {
			next.Pending = append(next.Pending, f)
		}
	}
	if len(next.Pending) == 0 {
		return nil
	}
	return next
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
