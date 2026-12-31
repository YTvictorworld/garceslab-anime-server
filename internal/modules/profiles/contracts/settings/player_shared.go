package settings

// Garceslab Anime (#393): the player preferences the TV and the web share. Four settings are kept
// once per profile and apply on every device: the subtitle languages, the audio languages,
// "Skip filler and recaps" and the time zone. Everything else stays per device (tv, web).
//
// Compatibility with the data and the clients from before the shared section
// (docs/features/profiles.md, "Shared player preferences"). The TV app and the web that ship with
// it write `shared` themselves; these rules only cover the move:
//
//   - Old data: a field missing from `shared` is taken once from the device sections. Both apps
//     seeded a profile with their whole snapshot, defaults included, so the copies are ranked: a
//     real choice over a current default over a previous default (player_shared_defaults.go,
//     every device's lists); same rank, the TV's copy.
//   - `shared` sent by a client always wins.
//   - The TV section stores only what the TV app sent; when read (Resolved) a profile that has
//     one gets the shared values copied into it, for TV apps that read only `tv`.
//   - Older TV apps write only `tv`. They send their whole snapshot (their first copy) when the
//     section has none of their settings, split over two requests: the time zone alone, and the
//     rest, in either order. A first copy only fills a missing shared value, never replaces one:
//     the subtitle and audio languages and skip filler are a first copy when the stored section
//     has no settings apart from a time zone; the time zone, when the section has none. Any other
//     value counts when it differs from the shared one (the TV sends only what changed). The new
//     TV app writes the four in `shared` and its other settings in `tv`, so an older TV's change
//     on a profile it also uses counts.
//   - Older web tabs send `videoCore`/`mediaCore` as whole objects: their copy counts only when
//     the saved web copy has that field, still equals the shared value and the tab's value
//     differs; invalid values are skipped. `web.timeZone` is sent only on a pick, so it counts.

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
	// AutoTranslateSubtitles is the profile's automatic subtitle translation on/off (#101; nil =
	// the server's default, on). The portal writes it here, the TV in tv.autoTranslateSubtitles:
	// a change in either is the profile's choice, and reading copies it into the TV section, which
	// is where the TV app reads it. The web has no copy of its own.
	AutoTranslateSubtitles *bool `json:"autoTranslateSubtitles,omitempty"`
}

// The web section's own copies of the shared values (the web player's setting names).
const (
	webSubtitleLanguagesKey = "preferredSubtitleLanguage" // in web.videoCore
	webAudioLanguagesKey    = "preferredAudioLanguage"    // in web.videoCore
	webSkipFillerKey        = "skipFillerEpisodes"        // in web.mediaCore
)

func (s *SharedPlayerPrefs) isEmpty() bool {
	return s == nil || (s.PreferredSubtitleLanguages == nil && s.PreferredAudioLanguages == nil &&
		s.SkipFillerEpisodes == nil && s.TimeZone == nil && s.AutoTranslateSubtitles == nil)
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
		AutoTranslateSubtitles:     t.AutoTranslateSubtitles,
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
// A profile without shared values has an empty `shared` object, so a client can tell the server
// has the section.
func (p *PlayerPrefs) Resolved() *PlayerPrefs {
	next := p.clonePrefs()
	next.resolveShared()
	next.copySharedToTV()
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
	if sh.PreferredSubtitleLanguages == nil {
		sh.PreferredSubtitleLanguages = resolveCopy(tv.PreferredSubtitleLanguages, web.PreferredSubtitleLanguages, rankSubtitleLanguages)
	}
	if sh.PreferredAudioLanguages == nil {
		sh.PreferredAudioLanguages = resolveCopy(tv.PreferredAudioLanguages, web.PreferredAudioLanguages, rankAudioLanguages)
	}
	if sh.SkipFillerEpisodes == nil {
		sh.SkipFillerEpisodes = resolveCopy(tv.SkipFillerEpisodes, web.SkipFillerEpisodes, rankSkipFiller)
	}
	if sh.TimeZone == nil {
		sh.TimeZone = resolveCopy(tv.TimeZone, web.TimeZone, rankTimeZone)
	}
	if sh.AutoTranslateSubtitles == nil {
		sh.AutoTranslateSubtitles = tv.AutoTranslateSubtitles // only the TV kept a copy
	}
	p.setShared(sh)
}

// resolveCopy chooses between the TV's and the web's copy of one setting: the one there is; when
// they disagree, the higher ranked (a real choice over a current default over a previous
// default), else the TV's.
func resolveCopy[T comparable](tv, web *T, rank func(T) int) *T {
	switch {
	case tv == nil:
		return web
	case web == nil || *tv == *web:
		return tv
	case rank(*web) > rank(*tv):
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
	if sh.AutoTranslateSubtitles != nil {
		p.TV.AutoTranslateSubtitles = sh.AutoTranslateSubtitles
	}
}

// sharedPatch is what one PATCH sends for the shared values, from each section.
type sharedPatch struct {
	clear    bool // "shared": null
	explicit SharedPlayerPrefs
	tv       SharedPlayerPrefs
	// tvFirstCopy: an older TV app's first copy of the languages and skip filler (the stored TV
	// section had no settings apart from a time zone); tvFirstZone: of the time zone (it had
	// none).
	tvFirstCopy bool
	tvFirstZone bool
	web         SharedPlayerPrefs
}

// apply updates p's shared values. before is the resolved shared section before the patch.
// Precedence: `shared` > the TV's copy > the web's copy. A TV value that is part of a first copy
// only fills a missing shared value; otherwise it counts when it differs from before. The web's values are already filtered (webSharedChanges).
func (sp *sharedPatch) apply(p *PlayerPrefs, before SharedPlayerPrefs) {
	if sp.clear {
		// The four settings go back to each device's default: no copy is left to read them from.
		before = SharedPlayerPrefs{}
		p.clearDeviceCopies()
	}
	sh := before
	sh.PreferredSubtitleLanguages = pick(before.PreferredSubtitleLanguages, sp.explicit.PreferredSubtitleLanguages, sp.tv.PreferredSubtitleLanguages, sp.web.PreferredSubtitleLanguages, sp.tvFirstCopy)
	sh.PreferredAudioLanguages = pick(before.PreferredAudioLanguages, sp.explicit.PreferredAudioLanguages, sp.tv.PreferredAudioLanguages, sp.web.PreferredAudioLanguages, sp.tvFirstCopy)
	sh.SkipFillerEpisodes = pick(before.SkipFillerEpisodes, sp.explicit.SkipFillerEpisodes, sp.tv.SkipFillerEpisodes, sp.web.SkipFillerEpisodes, sp.tvFirstCopy)
	sh.TimeZone = pick(before.TimeZone, sp.explicit.TimeZone, sp.tv.TimeZone, sp.web.TimeZone, sp.tvFirstZone)
	// TV apps never send it in their first copy (tvHasSettingsBesidesTimeZone): a TV value always
	// counts when it differs; `shared` wins in the same request.
	sh.AutoTranslateSubtitles = pick(before.AutoTranslateSubtitles, sp.explicit.AutoTranslateSubtitles, sp.tv.AutoTranslateSubtitles, nil, false)
	p.setShared(sh)
	p.mirrorAutoTranslateToTV()
}

// mirrorAutoTranslateToTV keeps the stored TV copy of the translation choice equal to the shared
// one (#101), so a TV section that has one never holds an older choice than the portal's.
func (p *PlayerPrefs) mirrorAutoTranslateToTV() {
	if p.TV == nil || p.TV.AutoTranslateSubtitles == nil || p.Shared == nil || p.Shared.AutoTranslateSubtitles == nil {
		return
	}
	v := *p.Shared.AutoTranslateSubtitles
	p.TV.AutoTranslateSubtitles = &v
}

// pick is one shared value after a patch.
func pick[T comparable](before, explicit, tv, web *T, tvFirstCopy bool) *T {
	if explicit != nil {
		return explicit
	}
	if tv != nil && (before == nil || (!tvFirstCopy && *tv != *before)) {
		return tv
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
		t.AutoTranslateSubtitles = nil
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

// tvHasSettingsBesidesTimeZone: the stored TV section has any of the settings TV apps send, apart
// from the time zone (sent in a request of its own). autoTranslateSubtitles doesn't count: TV apps
// don't send it in their snapshot.
func tvHasSettingsBesidesTimeZone(t *TVPlayerPrefs) bool {
	if t == nil {
		return false
	}
	c := *t
	c.TimeZone = nil
	c.AutoTranslateSubtitles = nil
	return c != (TVPlayerPrefs{})
}
