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
// device sections, the TV's copy first, the web's when the TV has none; invalid copies are skipped.
func TestSharedPlayerPrefsResolvedFromDeviceSections(t *testing.T) {
	cases := []struct {
		name, stored, want string
	}{
		{"nothing saved", `{}`, `null`},
		{"tv only", `{"tv": {"preferredSubtitleLanguages": "spa", "preferredAudioLanguages": "jpn", "skipFillerEpisodes": true, "timeZone": "America/Adak", "speed": 2}}`,
			`{"preferredSubtitleLanguages": "spa", "preferredAudioLanguages": "jpn", "skipFillerEpisodes": true, "timeZone": "America/Adak"}`},
		{"web only", `{"web": {"videoCore": {"preferredSubtitleLanguage": "es-419,spa", "preferredAudioLanguage": "jpn", "subtitleDelay": 1}, "mediaCore": {"skipFillerEpisodes": true, "volume": 0.3}, "timeZone": ""}}`,
			`{"preferredSubtitleLanguages": "es-419,spa", "preferredAudioLanguages": "jpn", "skipFillerEpisodes": true, "timeZone": ""}`},
		{"both: the tv first, field by field", `{"tv": {"preferredSubtitleLanguages": "eng", "skipFillerEpisodes": false}, "web": {"videoCore": {"preferredSubtitleLanguage": "spa", "preferredAudioLanguage": "jpn"}, "mediaCore": {"skipFillerEpisodes": true}, "timeZone": "Europe/Madrid"}}`,
			`{"preferredSubtitleLanguages": "eng", "preferredAudioLanguages": "jpn", "skipFillerEpisodes": false, "timeZone": "Europe/Madrid"}`},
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
			if got.Shared == nil {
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
	assert.Nil(t, got.Shared)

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
	assert.Equal(t, "spa,eng", *got.TV.PreferredSubtitleLanguages)
	assert.True(t, *got.TV.SkipFillerEpisodes)
	assert.Equal(t, "", *got.TV.TimeZone)
	assert.Equal(t, 1.5, *got.TV.Speed)
	assert.JSONEq(t, `{"subtitleDelay": 2}`, string(got.Web.VideoCore))

	// Only the fields sent change; null fields are left alone.
	got = applyPatch(t, got, `{"shared": {"preferredAudioLanguages": "jpn", "timeZone": null}}`)
	assert.JSONEq(t, `{"preferredSubtitleLanguages": "spa,eng", "preferredAudioLanguages": "jpn", "skipFillerEpisodes": true, "timeZone": ""}`, sharedJSON(t, got))

	// `shared` wins over the copies in the device sections of the same patch.
	got = applyPatch(t, got, `{"shared": {"preferredSubtitleLanguages": "fra"}, "tv": {"preferredSubtitleLanguages": "deu"}, "web": {"timeZone": "Europe/Paris"}}`)
	assert.Equal(t, "fra", *got.Shared.PreferredSubtitleLanguages)
	assert.Equal(t, "fra", *got.TV.PreferredSubtitleLanguages)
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
	cur := parsedPrefs(t, `{"shared": {"preferredSubtitleLanguages": "spa", "skipFillerEpisodes": false}}`)

	// It reads the shared values in its own section.
	read := cur.Resolved()
	require.NotNil(t, read.TV)
	assert.Equal(t, "spa", *read.TV.PreferredSubtitleLanguages)
	assert.False(t, *read.TV.SkipFillerEpisodes)

	// Its change reaches the shared values (and so the web).
	got := applyPatch(t, cur, `{"tv": {"preferredSubtitleLanguages": "eng", "skipFillerEpisodes": true, "timeZone": "America/Adak", "speed": 1.25}}`)
	assert.JSONEq(t, `{"preferredSubtitleLanguages": "eng", "skipFillerEpisodes": true, "timeZone": "America/Adak"}`, sharedJSON(t, got))
	assert.Equal(t, 1.25, *got.TV.Speed)

	// A value equal to the shared one changes nothing.
	got = applyPatch(t, got, `{"tv": {"preferredSubtitleLanguages": "eng"}}`)
	assert.Equal(t, "eng", *got.Shared.PreferredSubtitleLanguages)

	// Clearing the TV section keeps the shared values (and the TV's copy of them).
	got = applyPatch(t, got, `{"tv": null}`)
	assert.Equal(t, "eng", *got.Shared.PreferredSubtitleLanguages)
	require.NotNil(t, got.TV)
	assert.Equal(t, "eng", *got.TV.PreferredSubtitleLanguages)
	assert.Nil(t, got.TV.Speed)
}

// A web page loaded before the update (an open tab) still saves web.videoCore and web.mediaCore as
// whole objects, with its old copy of the shared values inside. Those count only when the saved
// web copy has the field and the value differs from it: a tab that changes something else
// resends its old value unchanged and must not undo a change made on the TV.
func TestSharedPlayerPrefsOldWebPage(t *testing.T) {
	cur := parsedPrefs(t, `{"tv": {"preferredSubtitleLanguages": "eng"},
		"web": {"videoCore": {"preferredSubtitleLanguage": "spa", "preferredAudioLanguage": "jpn", "subtitleDelay": 0}, "mediaCore": {"skipFillerEpisodes": false, "volume": 1}}}`)
	assert.Equal(t, "eng", *cur.Resolved().Shared.PreferredSubtitleLanguages, "the TV's copy first")

	// The old tab changes the subtitle delay: its (old) language comes along, unchanged.
	got := applyPatch(t, cur, `{"web": {"videoCore": {"preferredSubtitleLanguage": "spa", "preferredAudioLanguage": "jpn", "subtitleDelay": 1}}}`)
	assert.Equal(t, "eng", *got.Shared.PreferredSubtitleLanguages, "an unchanged web copy doesn't undo the shared value")
	assert.JSONEq(t, `{"preferredSubtitleLanguage": "spa", "preferredAudioLanguage": "jpn", "subtitleDelay": 1}`, string(got.Web.VideoCore))

	// The old tab changes the languages and "skip filler": they reach the shared values and the TV.
	got = applyPatch(t, got, `{"web": {"videoCore": {"preferredSubtitleLanguage": "es-419", "preferredAudioLanguage": "jpn", "subtitleDelay": 1}, "mediaCore": {"skipFillerEpisodes": true, "volume": 1}}}`)
	assert.Equal(t, "es-419", *got.Shared.PreferredSubtitleLanguages)
	assert.Equal(t, "es-419", *got.TV.PreferredSubtitleLanguages)
	assert.True(t, *got.Shared.SkipFillerEpisodes)
	assert.True(t, *got.TV.SkipFillerEpisodes)
	assert.Equal(t, "jpn", *got.Shared.PreferredAudioLanguages)

	// web.timeZone is sent only when it changes, so it always counts.
	got = applyPatch(t, got, `{"web": {"timeZone": "Europe/Madrid"}}`)
	assert.Equal(t, "Europe/Madrid", *got.Shared.TimeZone)
	assert.Equal(t, "Europe/Madrid", *got.TV.TimeZone)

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
	assert.Nil(t, got.Resolved().Shared)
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
