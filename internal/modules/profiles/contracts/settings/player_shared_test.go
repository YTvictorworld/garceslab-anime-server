package settings

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parsedPrefs(t *testing.T, js string) *PlayerPrefs {
	t.Helper()
	p, err := ParsePlayerPrefs(json.RawMessage(js))
	require.NoError(t, err)
	return p
}

func applyPatch(t *testing.T, cur *PlayerPrefs, js string) *PlayerPrefs {
	t.Helper()
	var patch PlayerPrefsPatch
	require.NoError(t, json.Unmarshal([]byte(js), &patch))
	next, err := patch.Apply(cur)
	require.NoError(t, err, js)
	return next
}

func sharedJSON(t *testing.T, p *PlayerPrefs) string {
	t.Helper()
	data, err := json.Marshal(p.Shared)
	require.NoError(t, err)
	return string(data)
}

// A profile saved before the shared section keeps its settings: the shared values come from the
// device sections (a real choice over a default, then the TV's copy; see
// TestSharedPlayerPrefsDefaultsDontBeatRealChoices); invalid copies are skipped.
func TestSharedPlayerPrefsResolvedFromDeviceSections(t *testing.T) {
	cases := []struct {
		name, stored, want string
	}{
		{"nothing saved", `{}`, `{}`},
		{"tv only", `{"tv": {"preferredSubtitleLanguages": "spa", "preferredAudioLanguages": "jpn", "skipFillerEpisodes": true, "timeZone": "America/Adak", "speed": 2}}`,
			`{"preferredSubtitleLanguages": "spa", "preferredAudioLanguages": "jpn", "skipFillerEpisodes": true, "timeZone": "America/Adak"}`},
		{"web only", `{"web": {"videoCore": {"preferredSubtitleLanguage": "es-419,spa", "preferredAudioLanguage": "jpn", "subtitleDelay": 1}, "mediaCore": {"skipFillerEpisodes": true, "volume": 0.3}, "timeZone": ""}}`,
			`{"preferredSubtitleLanguages": "es-419,spa", "preferredAudioLanguages": "jpn", "skipFillerEpisodes": true, "timeZone": ""}`},
		{"both: field by field", `{"tv": {"preferredSubtitleLanguages": "deu", "skipFillerEpisodes": true}, "web": {"videoCore": {"preferredSubtitleLanguage": "spa", "preferredAudioLanguage": "jpn"}, "mediaCore": {"skipFillerEpisodes": false}, "timeZone": "Europe/Madrid"}}`,
			`{"preferredSubtitleLanguages": "deu", "preferredAudioLanguages": "jpn", "skipFillerEpisodes": true, "timeZone": "Europe/Madrid"}`},
		{"shared saved wins", `{"shared": {"preferredSubtitleLanguages": "fra"}, "tv": {"preferredSubtitleLanguages": "eng", "preferredAudioLanguages": "jpn"}}`,
			`{"preferredSubtitleLanguages": "fra", "preferredAudioLanguages": "jpn"}`},
		{"invalid web copies are skipped", `{"web": {"videoCore": {"preferredSubtitleLanguage": 5, "preferredAudioLanguage": ""}, "mediaCore": {"skipFillerEpisodes": "yes"}, "timeZone": "America/Santo_Domingo"}}`,
			`{"preferredAudioLanguages": "", "timeZone": "America/Santo_Domingo"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parsedPrefs(t, tc.stored).Resolved()
			assert.JSONEq(t, tc.want, sharedJSON(t, got))
			require.NoError(t, got.Validate())
			if got.Shared.isEmpty() || parsedPrefs(t, tc.stored).TV == nil {
				// No TV section is made up for a profile without one.
				assert.Nil(t, got.TV)
				return
			}
			// The TV section carries the shared values for TV apps that read only `tv`.
			require.NotNil(t, got.TV)
			assert.Equal(t, got.Shared.PreferredSubtitleLanguages, got.TV.PreferredSubtitleLanguages)
			assert.Equal(t, got.Shared.PreferredAudioLanguages, got.TV.PreferredAudioLanguages)
			assert.Equal(t, got.Shared.SkipFillerEpisodes, got.TV.SkipFillerEpisodes)
			assert.Equal(t, got.Shared.TimeZone, got.TV.TimeZone)
		})
	}

	// A web copy too long to be a valid shared value is skipped.
	long := strings.Repeat("a", maxPrefString+1)
	got := parsedPrefs(t, `{"web": {"videoCore": {"preferredSubtitleLanguage": "`+long+`"}}}`).Resolved()
	assert.True(t, got.Shared.isEmpty())

	// Resolving doesn't touch the stored value it was given.
	stored := parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "spa"}}`)
	_ = stored.Resolved()
	assert.Nil(t, stored.Shared)
}

// The new clients write `shared`: the TV section's copy follows; the web section is left as it is
// (the web reads `shared`), and the other per-device settings are kept.
func TestSharedPlayerPrefsWrittenDirectly(t *testing.T) {
	cur := parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "eng", "speed": 1.5}, "web": {"videoCore": {"subtitleDelay": 2}}}`)
	got := applyPatch(t, cur, `{"shared": {"preferredSubtitleLanguages": "spa,eng", "skipFillerEpisodes": true, "timeZone": ""}}`)
	assert.JSONEq(t, `{"preferredSubtitleLanguages": "spa,eng", "skipFillerEpisodes": true, "timeZone": ""}`, sharedJSON(t, got))
	assert.Equal(t, "spa,eng", *got.Resolved().TV.PreferredSubtitleLanguages)
	assert.True(t, *got.Resolved().TV.SkipFillerEpisodes)
	assert.Equal(t, "", *got.Resolved().TV.TimeZone)
	assert.Equal(t, 1.5, *got.TV.Speed)
	assert.JSONEq(t, `{"subtitleDelay": 2}`, string(got.Web.VideoCore))

	// Only the fields sent change; null fields are left alone.
	got = applyPatch(t, got, `{"shared": {"preferredAudioLanguages": "jpn", "timeZone": null}}`)
	assert.JSONEq(t, `{"preferredSubtitleLanguages": "spa,eng", "preferredAudioLanguages": "jpn", "skipFillerEpisodes": true, "timeZone": ""}`, sharedJSON(t, got))

	// `shared` wins over the copies in the device sections of the same patch.
	got = applyPatch(t, got, `{"shared": {"preferredSubtitleLanguages": "fra"}, "tv": {"preferredSubtitleLanguages": "deu"}, "web": {"timeZone": "Europe/Paris"}}`)
	assert.Equal(t, "fra", *got.Shared.PreferredSubtitleLanguages)
	assert.Equal(t, "fra", *got.Resolved().TV.PreferredSubtitleLanguages)
	assert.Equal(t, "Europe/Paris", *got.Shared.TimeZone, "a field `shared` doesn't send can come from a device section")

	// The first write stores the shared values resolved from the device sections.
	got = applyPatch(t, parsedPrefs(t, `{"tv": {"preferredAudioLanguages": "jpn"}}`), `{"tv": {"speed": 2}}`)
	assert.JSONEq(t, `{"preferredAudioLanguages": "jpn"}`, sharedJSON(t, got))
}

func TestSharedPlayerPrefsValidation(t *testing.T) {
	long := `"` + strings.Repeat("x", maxPrefString+1) + `"`
	for _, bad := range []string{
		`{"shared": {"timeZone": "America/Santo Domingo"}}`,
		`{"shared": {"timeZone": 4}}`,
		`{"shared": {"preferredSubtitleLanguages": ` + long + `}}`,
		`{"shared": {"preferredAudioLanguages": 3}}`,
		`{"shared": {"skipFillerEpisodes": "yes"}}`,
		`{"shared": {"subtitleFontSize": 40}}`, // per device, not shared
		`{"shared": [1]}`,
	} {
		var patch PlayerPrefsPatch
		require.NoError(t, json.Unmarshal([]byte(bad), &patch))
		_, err := patch.Apply(&PlayerPrefs{})
		assert.ErrorIs(t, err, ErrInvalidSetting, bad)
	}
	// Stored data with an invalid shared value is refused like any other section.
	assert.ErrorIs(t, parsedPrefs(t, `{"shared": {"timeZone": "not a zone"}}`).Validate(), ErrInvalidSetting)
}

// A TV app written before the shared section reads and writes only `tv`. It sends only the
// values it changed, so a value that differs from the shared one is a change made on that TV.
func TestSharedPlayerPrefsOldTVApp(t *testing.T) {
	cur := parsedPrefs(t, `{"shared": {"preferredSubtitleLanguages": "spa", "skipFillerEpisodes": false}, "tv": {"speed": 1, "preferredSubtitleLanguages": "spa", "skipFillerEpisodes": false, "timeZone": ""}}`)

	// It reads the shared values in its own section.
	read := cur.Resolved()
	require.NotNil(t, read.TV)
	assert.Equal(t, "spa", *read.TV.PreferredSubtitleLanguages)
	assert.False(t, *read.TV.SkipFillerEpisodes)

	// Its change reaches the shared values (and so the web).
	got := applyPatch(t, cur, `{"tv": {"preferredSubtitleLanguages": "deu", "skipFillerEpisodes": true, "timeZone": "America/Adak", "speed": 1.25}}`)
	assert.JSONEq(t, `{"preferredSubtitleLanguages": "deu", "skipFillerEpisodes": true, "timeZone": "America/Adak"}`, sharedJSON(t, got))
	assert.Equal(t, 1.25, *got.TV.Speed)

	// A value equal to the shared one changes nothing.
	got = applyPatch(t, got, `{"tv": {"preferredSubtitleLanguages": "deu"}}`)
	assert.Equal(t, "deu", *got.Shared.PreferredSubtitleLanguages)

	// Clearing the TV section keeps the shared values; the next TV write is a first copy again.
	got = applyPatch(t, got, `{"tv": null}`)
	assert.Equal(t, "deu", *got.Shared.PreferredSubtitleLanguages)
	assert.Nil(t, got.TV)
}

// A web page loaded before the update (an open tab) still saves web.videoCore and web.mediaCore as
// whole objects, with its old copy of the shared values inside. Those count only when the saved
// web copy has the field, still equals the shared value and the patch's value differs from it: a
// tab that changes something else resends its old value unchanged and must not undo a change
// made on the TV (see also TestSharedPlayerPrefsOldWebTabCantRevertTheTV).
func TestSharedPlayerPrefsOldWebPage(t *testing.T) {
	cur := parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "spa"},
		"web": {"videoCore": {"preferredSubtitleLanguage": "spa", "preferredAudioLanguage": "jpn", "subtitleDelay": 0}, "mediaCore": {"skipFillerEpisodes": false, "volume": 1}}}`)

	// The old tab changes the languages and "skip filler": they reach the shared values and the TV.
	got := applyPatch(t, cur, `{"web": {"videoCore": {"preferredSubtitleLanguage": "es-419", "preferredAudioLanguage": "jpn", "subtitleDelay": 0}, "mediaCore": {"skipFillerEpisodes": true, "volume": 1}}}`)
	assert.Equal(t, "es-419", *got.Shared.PreferredSubtitleLanguages)
	assert.Equal(t, "es-419", *got.Resolved().TV.PreferredSubtitleLanguages)
	assert.True(t, *got.Shared.SkipFillerEpisodes)
	assert.True(t, *got.Resolved().TV.SkipFillerEpisodes)
	assert.Equal(t, "jpn", *got.Shared.PreferredAudioLanguages)

	// Then the TV changes the subtitle languages, and the old tab changes the subtitle delay: its
	// (now old) language comes along, unchanged, and doesn't undo the TV's change.
	got = applyPatch(t, got, `{"tv": {"preferredSubtitleLanguages": "eng"}}`)
	got = applyPatch(t, got, `{"web": {"videoCore": {"preferredSubtitleLanguage": "es-419", "preferredAudioLanguage": "jpn", "subtitleDelay": 1}}}`)
	assert.Equal(t, "eng", *got.Shared.PreferredSubtitleLanguages, "an unchanged web copy doesn't undo the shared value")
	assert.JSONEq(t, `{"preferredSubtitleLanguage": "es-419", "preferredAudioLanguage": "jpn", "subtitleDelay": 1}`, string(got.Web.VideoCore))

	// web.timeZone is sent only when it changes, so it always counts.
	got = applyPatch(t, got, `{"web": {"timeZone": "Europe/Madrid"}}`)
	assert.Equal(t, "Europe/Madrid", *got.Shared.TimeZone)
	assert.Equal(t, "Europe/Madrid", *got.Resolved().TV.TimeZone)

	// A first web copy (the old page seeding a profile that had none) is not a change: the shared
	// value the TV saved stays.
	cur = parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "eng", "skipFillerEpisodes": true}}`)
	got = applyPatch(t, cur, `{"web": {"videoCore": {"preferredSubtitleLanguage": "spa"}, "mediaCore": {"skipFillerEpisodes": false}}}`)
	assert.Equal(t, "eng", *got.Shared.PreferredSubtitleLanguages)
	assert.True(t, *got.Shared.SkipFillerEpisodes)

	// The new web page saves its objects without the shared fields: nothing changes either.
	got = applyPatch(t, got, `{"web": {"videoCore": {"subtitleDelay": 3}, "mediaCore": {"volume": 0.2}}}`)
	assert.Equal(t, "eng", *got.Shared.PreferredSubtitleLanguages)
	assert.True(t, *got.Shared.SkipFillerEpisodes)
}

// "shared": null puts the four settings back to each device's default: no copy is left in the
// device sections to read them from again; the other settings are kept.
func TestSharedPlayerPrefsCleared(t *testing.T) {
	cur := parsedPrefs(t, `{"shared": {"preferredSubtitleLanguages": "spa", "timeZone": "Europe/Madrid"},
		"tv": {"preferredSubtitleLanguages": "spa", "timeZone": "Europe/Madrid", "speed": 2},
		"web": {"videoCore": {"preferredSubtitleLanguage": "spa", "subtitleDelay": 1}, "mediaCore": {"skipFillerEpisodes": true, "volume": 1}, "timeZone": "Europe/Madrid"}}`)
	got := applyPatch(t, cur, `{"shared": null}`)
	assert.Nil(t, got.Shared)
	assert.True(t, got.Resolved().Shared.isEmpty())
	assert.Nil(t, got.TV.PreferredSubtitleLanguages)
	assert.Nil(t, got.TV.TimeZone)
	assert.Equal(t, 2.0, *got.TV.Speed)
	assert.JSONEq(t, `{"subtitleDelay": 1}`, string(got.Web.VideoCore))
	assert.JSONEq(t, `{"volume": 1}`, string(got.Web.MediaCore))
	assert.Nil(t, got.Web.TimeZone)

	// Cleared and set again in the same request: the device value applies.
	got = applyPatch(t, cur, `{"shared": null, "tv": {"preferredAudioLanguages": "jpn"}}`)
	assert.JSONEq(t, `{"preferredAudioLanguages": "jpn"}`, sharedJSON(t, got))
}

// The TV app's and the web's default values, as they seed a profile (review of #396, H1).
const (
	tvDefaultSubtitles  = "es-419, spa, es, spanish, eng, en, english"
	tvDefaultAudio      = "jpn, jp, ja, japanese"
	webDefaultSubtitles = "es-419,spa,es,spanish,eng,en,english"
	webDefaultAudio     = "jpn,jp,jap,japanese"
)

// Both apps seed a profile with their whole snapshot, defaults included. When the TV's and the
// web's copies disagree, a copy equal to a default (a value nobody chose) doesn't beat a real
// choice on the other device; "the TV first" only decides between two real choices.
func TestSharedPlayerPrefsDefaultsDontBeatRealChoices(t *testing.T) {
	got := parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "`+tvDefaultSubtitles+`", "preferredAudioLanguages": "`+tvDefaultAudio+`", "skipFillerEpisodes": false, "timeZone": "", "speed": 1},
		"web": {"videoCore": {"preferredSubtitleLanguage": "fra", "preferredAudioLanguage": "spa"}, "mediaCore": {"skipFillerEpisodes": true}, "timeZone": "Europe/Madrid"}}`).Resolved()
	assert.JSONEq(t, `{"preferredSubtitleLanguages": "fra", "preferredAudioLanguages": "spa", "skipFillerEpisodes": true, "timeZone": "Europe/Madrid"}`, sharedJSON(t, got), "the web's real choices win over the TV's defaults")

	got = parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "deu", "preferredAudioLanguages": "spa", "skipFillerEpisodes": true, "timeZone": "America/Adak"},
		"web": {"videoCore": {"preferredSubtitleLanguage": "`+webDefaultSubtitles+`", "preferredAudioLanguage": "`+webDefaultAudio+`"}, "mediaCore": {"skipFillerEpisodes": false}, "timeZone": ""}}`).Resolved()
	assert.JSONEq(t, `{"preferredSubtitleLanguages": "deu", "preferredAudioLanguages": "spa", "skipFillerEpisodes": true, "timeZone": "America/Adak"}`, sharedJSON(t, got), "the TV's real choices win over the web's defaults")

	got = parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "deu"}, "web": {"videoCore": {"preferredSubtitleLanguage": "fra"}}}`).Resolved()
	assert.Equal(t, "deu", *got.Shared.PreferredSubtitleLanguages, "two real choices: the TV's")

	// The previous defaults (English only) count as defaults too.
	got = parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "eng, en, english"}, "web": {"videoCore": {"preferredSubtitleLanguage": "spa"}}}`).Resolved()
	assert.Equal(t, "spa", *got.Shared.PreferredSubtitleLanguages)
}

// An older TV app's first copy (its whole snapshot, sent when its section has none of its
// settings) only fills shared values the profile doesn't have; it never replaces one, so a
// profile only the web used doesn't lose its values, and the TV's defaults don't override a web
// choice. The trade-off: a real choice made on that TV before it's updated isn't uploaded when
// the profile already has a value. No TV section is made up for such a profile.
func TestSharedPlayerPrefsTVFirstCopyOnlyFills(t *testing.T) {
	cur := parsedPrefs(t, `{"web": {"videoCore": {"preferredSubtitleLanguage": "`+webDefaultSubtitles+`", "preferredAudioLanguage": "`+webDefaultAudio+`"}, "mediaCore": {"skipFillerEpisodes": false}}}`)
	assert.Nil(t, cur.Resolved().TV, "no TV section is made up for a TV app to adopt")

	got := applyPatch(t, cur, `{"tv": {"preferredSubtitleLanguages": "`+tvDefaultSubtitles+`", "preferredAudioLanguages": "fra", "skipFillerEpisodes": true, "timeZone": "America/Adak", "speed": 1.5}}`)
	assert.Equal(t, webDefaultAudio, *got.Shared.PreferredAudioLanguages, "an existing shared value is kept")
	assert.False(t, *got.Shared.SkipFillerEpisodes)
	assert.Equal(t, "America/Adak", *got.Shared.TimeZone, "a missing one is filled")
	assert.Equal(t, 1.5, *got.TV.Speed)
	assert.Equal(t, webDefaultAudio, *got.Resolved().TV.PreferredAudioLanguages, "read, the TV section carries the shared values")

	// A real choice made on the web stays when a TV's first copy brings its defaults.
	cur = parsedPrefs(t, `{"shared": {"skipFillerEpisodes": true, "timeZone": "Europe/Madrid", "preferredAudioLanguages": "spa"}}`)
	got = applyPatch(t, cur, `{"tv": {"skipFillerEpisodes": false, "timeZone": "", "preferredAudioLanguages": "`+tvDefaultAudio+`", "speed": 1}}`)
	assert.JSONEq(t, `{"skipFillerEpisodes": true, "timeZone": "Europe/Madrid", "preferredAudioLanguages": "spa"}`, sharedJSON(t, got))

	// After its first copy, the TV's changes count, back to a default included.
	got = applyPatch(t, got, `{"tv": {"skipFillerEpisodes": true}}`)
	got = applyPatch(t, got, `{"tv": {"skipFillerEpisodes": false}}`)
	assert.False(t, *got.Shared.SkipFillerEpisodes)
	got = applyPatch(t, got, `{"tv": {"preferredAudioLanguages": "fra"}}`)
	assert.Equal(t, "fra", *got.Shared.PreferredAudioLanguages)
}

// An old web tab compares its whole objects with the saved web copy; that copy is stale once the
// TV changed the shared value, so a second old tab must not put an even older value back (M2).
func TestSharedPlayerPrefsOldWebTabCantRevertTheTV(t *testing.T) {
	cur := parsedPrefs(t, `{"shared": {"preferredSubtitleLanguages": "eng"}, "tv": {"preferredSubtitleLanguages": "eng"},
		"web": {"videoCore": {"preferredSubtitleLanguage": "fra", "subtitleDelay": 0}}}`)
	got := applyPatch(t, cur, `{"web": {"videoCore": {"preferredSubtitleLanguage": "spa", "subtitleDelay": 1}}}`)
	assert.Equal(t, "eng", *got.Shared.PreferredSubtitleLanguages)
	assert.Equal(t, "eng", *got.Resolved().TV.PreferredSubtitleLanguages)
	assert.JSONEq(t, `{"preferredSubtitleLanguage": "spa", "subtitleDelay": 1}`, string(got.Web.VideoCore), "its own settings are still saved")
}

// A web copy that isn't a valid shared value is skipped, not a reason to refuse the web patch (L1).
func TestSharedPlayerPrefsInvalidWebCopySkipped(t *testing.T) {
	cur := parsedPrefs(t, `{"web": {"videoCore": {"preferredSubtitleLanguage": "spa"}}}`)
	long := strings.Repeat("a", maxPrefString+1)
	got := applyPatch(t, cur, `{"web": {"videoCore": {"preferredSubtitleLanguage": "`+long+`", "subtitleDelay": 1}}}`)
	assert.Equal(t, "spa", *got.Shared.PreferredSubtitleLanguages)
}

// The TV app sends its first copy in two requests (the time zone alone, right after the rest), in
// either order. Whichever arrives second is still part of the first copy: its defaults must not
// replace real shared values (second review of #396, H-A). The first copy is decided per field,
// from what the TV itself sent; the TV section stores only that, and the shared copies are added
// when the preferences are read.
func TestSharedPlayerPrefsTVFirstCopyInTwoRequests(t *testing.T) {
	stored := `{"shared": {"preferredSubtitleLanguages": "fra", "timeZone": "Europe/Madrid"}}`
	main := `{"tv": {"preferredSubtitleLanguages": "` + tvDefaultSubtitles + `", "skipFillerEpisodes": false, "speed": 1}}`
	zone := `{"tv": {"timeZone": ""}}`

	for name, order := range map[string][]string{"main first": {main, zone}, "time zone first": {zone, main}} {
		t.Run(name, func(t *testing.T) {
			got := parsedPrefs(t, stored)
			for _, req := range order {
				got = applyPatch(t, got, req)
			}
			assert.Equal(t, "fra", *got.Shared.PreferredSubtitleLanguages)
			assert.Equal(t, "Europe/Madrid", *got.Shared.TimeZone)
			assert.False(t, *got.Shared.SkipFillerEpisodes, "a value the profile didn't have is taken")

			// The TV section stores what the TV sent; reading adds the shared values to it.
			assert.Equal(t, tvDefaultSubtitles, *got.TV.PreferredSubtitleLanguages)
			read := got.Resolved()
			assert.Equal(t, "fra", *read.TV.PreferredSubtitleLanguages)
			assert.Equal(t, "Europe/Madrid", *read.TV.TimeZone)

			// After its first copy, the TV's changes count, back to a default included.
			got = applyPatch(t, got, `{"tv": {"timeZone": "America/Adak"}}`)
			got = applyPatch(t, got, `{"tv": {"timeZone": ""}}`)
			assert.Equal(t, "", *got.Shared.TimeZone)
		})
	}
}

// Defaults rank below real choices, and the previous defaults (English only, and older upstream
// ones) below the current ones (second review, L-c and L-d).
func TestSharedPlayerPrefsDefaultsRanked(t *testing.T) {
	got := parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "eng, en, english"}, "web": {"videoCore": {"preferredSubtitleLanguage": "`+webDefaultSubtitles+`"}}}`).Resolved()
	assert.Equal(t, webDefaultSubtitles, *got.Shared.PreferredSubtitleLanguages, "the current default over the previous one")

	got = parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "`+tvDefaultSubtitles+`"}, "web": {"videoCore": {"preferredSubtitleLanguage": "eng"}}}`).Resolved()
	assert.Equal(t, tvDefaultSubtitles, *got.Shared.PreferredSubtitleLanguages, "the web's old upstream default (eng) is a default")

	got = parsedPrefs(t, `{"tv": {"preferredAudioLanguages": "`+tvDefaultAudio+`"}, "web": {"videoCore": {"preferredAudioLanguage": "jpn"}}}`).Resolved()
	assert.Equal(t, tvDefaultAudio, *got.Shared.PreferredAudioLanguages, "jpn alone was the web's audio default")

	// Any device's default counts, in either copy (old data doesn't say which device wrote it).
	got = parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "en,eng"}, "web": {"videoCore": {"preferredSubtitleLanguage": "fra"}}}`).Resolved()
	assert.Equal(t, "fra", *got.Shared.PreferredSubtitleLanguages)
	got = parsedPrefs(t, `{"tv": {"preferredAudioLanguages": "jpn,jp,jap"}, "web": {"videoCore": {"preferredAudioLanguage": "spa"}}}`).Resolved()
	assert.Equal(t, "spa", *got.Shared.PreferredAudioLanguages)
}

// A TV section saved by TV 1.0, which had no time zone: newer TV apps see a TV section and send
// only their changes. The server can't tell their first time zone change from the second half of
// a split first copy (both are a time zone alone, for a section without one), so it is treated
// as a first copy: it fills a missing shared zone, and doesn't replace one chosen on the web.
// From then on the section has a time zone and the TV's changes count, back to a default
// included. Nothing stored is ever lost.
func TestSharedPlayerPrefsTVSectionWithoutAField(t *testing.T) {
	v10 := `{"tv": {"preferredSubtitleLanguages": "spa", "skipFillerEpisodes": false, "speed": 1}}`
	got := applyPatch(t, parsedPrefs(t, v10), `{"tv": {"timeZone": "America/Adak"}}`)
	assert.Equal(t, "America/Adak", *got.Shared.TimeZone, "no shared zone: the TV's change fills it")

	withWebZone := `{"shared": {"timeZone": "Europe/Madrid"}, "tv": {"preferredSubtitleLanguages": "spa", "skipFillerEpisodes": false, "speed": 1}}`
	got = applyPatch(t, parsedPrefs(t, withWebZone), `{"tv": {"timeZone": "America/Adak"}}`)
	assert.Equal(t, "Europe/Madrid", *got.Shared.TimeZone, "the zone chosen on the web is kept")
	got = applyPatch(t, got, `{"tv": {"timeZone": "America/Adak"}}`)
	assert.Equal(t, "America/Adak", *got.Shared.TimeZone, "the TV's next change counts")
	got = applyPatch(t, got, `{"tv": {"timeZone": ""}}`)
	assert.Equal(t, "", *got.Shared.TimeZone, "back to Automatic counts")
}

// Half a first copy: the time zone request never arrives. The other fields' later changes count;
// the time zone stays a first copy (fill-only) until the TV sends it once.
func TestSharedPlayerPrefsHalfDoneFirstCopy(t *testing.T) {
	cur := parsedPrefs(t, `{"shared": {"preferredSubtitleLanguages": "fra", "timeZone": "Europe/Madrid"}}`)
	got := applyPatch(t, cur, `{"tv": {"preferredSubtitleLanguages": "`+tvDefaultSubtitles+`", "skipFillerEpisodes": false, "speed": 1}}`)
	assert.Equal(t, "fra", *got.Shared.PreferredSubtitleLanguages)
	got = applyPatch(t, got, `{"tv": {"preferredSubtitleLanguages": "`+tvDefaultSubtitles+`"}}`)
	assert.Equal(t, tvDefaultSubtitles, *got.Shared.PreferredSubtitleLanguages, "a later change counts, back to a default included")
}

// Data saved by earlier test builds of the shared section carries a private bookkeeping key: it
// is ignored, left out of the next save, and never shown to clients, whatever its case.
func TestSharedPlayerPrefsLeftoverBookkeepingIgnored(t *testing.T) {
	raw := `{"garceslabInternal": {"tvSeeding": {"pending": ["timeZone"], "since": 1}}, "GarcesLabInternal": 1, "shared": {"timeZone": "Europe/Madrid"}, "tv": {"speed": 1}}`
	got := applyPatch(t, parsedPrefs(t, raw), `{"tv": {"timeZone": ""}}`)
	data, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, strings.ToLower(string(data)), "garceslabinternal")
	assert.Equal(t, "Europe/Madrid", *got.Shared.TimeZone, "the time zone is still a first copy here (the section had none)")

	st := &ProfileSettings{Player: json.RawMessage(raw)}
	out, err := json.Marshal(st.ForClients())
	require.NoError(t, err)
	assert.NotContains(t, strings.ToLower(string(out)), "garceslabinternal")
	assert.Contains(t, string(out), "Europe/Madrid")
}

// A profile without shared values answers "shared": {} so clients can tell the server has them
// (third review, L-3).
func TestSharedPlayerPrefsEmptyIsAnObject(t *testing.T) {
	data, err := json.Marshal((&PlayerPrefs{}).Resolved())
	require.NoError(t, err)
	assert.JSONEq(t, `{"shared": {}}`, string(data))
}

// Mixed TV versions: the new TV app writes the four settings in `shared`, never in `tv`, so the
// stored TV section has its other settings but none of those. An older TV's change of one of them
// is a deliberate change, not a first copy. The same after "shared": null emptied the TV's copies,
// and for the older TV's one-time subtitle default migration.
func TestSharedPlayerPrefsMixedTVVersions(t *testing.T) {
	cur := parsedPrefs(t, `{"shared": {"preferredSubtitleLanguages": "fra", "preferredAudioLanguages": "jpn", "skipFillerEpisodes": false}, "tv": {"speed": 1.25, "subtitleFontSize": 40}}`)
	got := applyPatch(t, cur, `{"tv": {"preferredSubtitleLanguages": "eng"}}`)
	assert.Equal(t, "eng", *got.Shared.PreferredSubtitleLanguages)
	got = applyPatch(t, cur, `{"tv": {"skipFillerEpisodes": true}}`)
	assert.True(t, *got.Shared.SkipFillerEpisodes)
	got = applyPatch(t, cur, `{"tv": {"preferredSubtitleLanguages": "`+tvDefaultSubtitles+`"}}`)
	assert.Equal(t, tvDefaultSubtitles, *got.Shared.PreferredSubtitleLanguages, "the subtitle default migration is saved")

	cleared := applyPatch(t, parsedPrefs(t, `{"shared": {"preferredAudioLanguages": "jpn"}, "tv": {"preferredAudioLanguages": "jpn", "speed": 1}}`), `{"shared": null}`)
	cleared = applyPatch(t, cleared, `{"shared": {"preferredAudioLanguages": "spa"}}`)
	got = applyPatch(t, cleared, `{"tv": {"preferredAudioLanguages": "fra"}}`)
	assert.Equal(t, "fra", *got.Shared.PreferredAudioLanguages, "after shared: null")

	// The time zone keeps its own rule: a section without one gets a first copy (fill-only).
	got = applyPatch(t, cur, `{"tv": {"timeZone": ""}}`)
	assert.Equal(t, "", *got.Shared.TimeZone, "no shared zone: filled")
}

// #101: automatic translation on/off is the profile's choice on the TV and the portal: the
// portal writes `shared.autoTranslateSubtitles`, the TV `tv.autoTranslateSubtitles`, and each
// change shows on the other side (the TV still reads tv.*).
func TestAutoTranslateMirroredBetweenSharedAndTV(t *testing.T) {
	// Old data: only the TV had it; reading moves it into shared.
	p := parsedPrefs(t, `{"tv":{"autoTranslateSubtitles":false,"subtitleFontSize":40}}`).Resolved()
	require.NotNil(t, p.Shared.AutoTranslateSubtitles)
	assert.False(t, *p.Shared.AutoTranslateSubtitles)

	// The portal turns it on: the TV section reads it, stored and resolved.
	next := applyPatch(t, parsedPrefs(t, `{"tv":{"autoTranslateSubtitles":false,"subtitleFontSize":40}}`), `{"shared":{"autoTranslateSubtitles":true}}`)
	assert.True(t, *next.Shared.AutoTranslateSubtitles)
	assert.True(t, *next.TV.AutoTranslateSubtitles, "the stored TV copy follows the portal")
	assert.True(t, *next.Resolved().TV.AutoTranslateSubtitles)

	// The TV turns it off again: shared follows.
	next = applyPatch(t, next, `{"tv":{"autoTranslateSubtitles":false}}`)
	assert.False(t, *next.Shared.AutoTranslateSubtitles)
	assert.False(t, *next.Resolved().TV.AutoTranslateSubtitles)

	// A profile without a TV section: the portal's choice is kept in shared only, and a TV
	// joining later reads it from its section once it has one.
	web := applyPatch(t, &PlayerPrefs{}, `{"shared":{"autoTranslateSubtitles":false}}`)
	assert.Nil(t, web.TV, "no TV section is made up")
	assert.False(t, *web.Shared.AutoTranslateSubtitles)
	joined := applyPatch(t, web, `{"tv":{"subtitleFontSize":30}}`).Resolved()
	assert.False(t, *joined.TV.AutoTranslateSubtitles)

	// In one request `shared` wins over `tv`.
	both := applyPatch(t, &PlayerPrefs{}, `{"shared":{"autoTranslateSubtitles":true},"tv":{"autoTranslateSubtitles":false}}`)
	assert.True(t, *both.Shared.AutoTranslateSubtitles)

	// "shared": null clears it everywhere (back to the server's default).
	cleared := applyPatch(t, next, `{"shared":null}`)
	assert.Nil(t, cleared.Resolved().Shared.AutoTranslateSubtitles)
	assert.Nil(t, cleared.Resolved().TV.AutoTranslateSubtitles)

	// It isn't part of an older TV app's first copy: such a copy still fills the languages.
	first := applyPatch(t, parsedPrefs(t, `{"tv":{"autoTranslateSubtitles":true}}`), `{"tv":{"preferredSubtitleLanguages":"eng"}}`)
	assert.Equal(t, "eng", *first.Shared.PreferredSubtitleLanguages)
}
