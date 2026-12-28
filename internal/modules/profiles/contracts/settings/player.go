package settings

// Garceslab Anime (phase 4): player preferences per profile (plan §3.7.3).
// They used to live only on each device (MMKV on the TV, localStorage on the
// web). They are stored in profile_settings.value.player, one section per
// client, so they follow the profile from one device to another. Device-bound
// settings (video output, external player, gestures, API keys) stay on the
// device and are not accepted here.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"time"
)

// TVPlayerPrefs are the TV app's player preferences that follow the profile.
// Every field is optional: nil = the app's default (or its local value).
// SkipFillerEpisodes: "next episode" jumps over filler and recap episodes
// when the anime's episode tags are known (Garceslab Anime).
// TimeZone: the IANA time zone the TV shows airing times and Schedule days in
// ("America/Santo_Domingo"); "" = automatic, the TV's own zone (Garceslab Anime).
type TVPlayerPrefs struct {
	PreferredAudioLanguages    *string  `json:"preferredAudioLanguages,omitempty"`
	PreferredSubtitleLanguages *string  `json:"preferredSubtitleLanguages,omitempty"`
	IgnoredSubtitleLabels      *string  `json:"ignoredSubtitleLabels,omitempty"`
	ShowSubtitles              *bool    `json:"showSubtitles,omitempty"`
	SubtitleFontSize           *int     `json:"subtitleFontSize,omitempty"`
	AssRendering               *bool    `json:"assRendering,omitempty"`
	AutoPlay                   *bool    `json:"autoPlay,omitempty"`
	AutoNextEpisode            *bool    `json:"autoNextEpisode,omitempty"`
	SkipFillerEpisodes         *bool    `json:"skipFillerEpisodes,omitempty"`
	AutoSkipOpEd               *bool    `json:"autoSkipOpEd,omitempty"`
	SkipDurationSec            *int     `json:"skipDurationSec,omitempty"`
	ButtonSeekSec              *int     `json:"buttonSeekSec,omitempty"`
	DoubleTapSeekSec           *int     `json:"doubleTapSeekSec,omitempty"`
	Speed                      *float64 `json:"speed,omitempty"`
	LongPressFastForwardSpeed  *float64 `json:"longPressFastForwardSpeed,omitempty"`
	TimeZone                   *string  `json:"timeZone,omitempty"`
	// Garceslab Anime: automatic subtitle translation (docs/features/subtitle-translation.md)
	// and "prepare the next episode" (#76). nil = the server's default.
	// AutoTranslateSubtitles: translate files without Spanish subtitles automatically (default
	// on). It is the profile's only translation choice: the variant, the quality, what parts not
	// translated yet show, timing correction and "prepare the next episode" are server settings
	// (Settings → Translation).
	AutoTranslateSubtitles *bool `json:"autoTranslateSubtitles,omitempty"`
}

// WebPlayerPrefs are the web player's preferences: the video core settings
// (languages, subtitle and caption styles, video enhancement) and the media
// core preferences (autoplay, auto next, auto skip, volume, speed). They are
// stored as the web app writes them (JSON objects, size-capped).
// TimeZone: the IANA time zone the web app shows airing times and Schedule days
// in ("America/Santo_Domingo"); "" or absent = automatic, the browser's own zone
// (Garceslab Anime).
type WebPlayerPrefs struct {
	VideoCore json.RawMessage `json:"videoCore,omitempty"`
	MediaCore json.RawMessage `json:"mediaCore,omitempty"`
	TimeZone  *string         `json:"timeZone,omitempty"`
}

// PlayerPrefs is profile_settings.value.player.
// Shared: the settings the TV and the web share (#393, player_shared.go). The stored TV section
// keeps what the TV sent; read through Resolved, it carries a copy of the shared values for the
// TV apps that read only `tv`.
type PlayerPrefs struct {
	Shared    *SharedPlayerPrefs `json:"shared,omitempty"`
	TV        *TVPlayerPrefs     `json:"tv,omitempty"`
	Web       *WebPlayerPrefs    `json:"web,omitempty"`
	UpdatedAt int64              `json:"updatedAt,omitempty"`

	// internal is the shared section's bookkeeping (player_shared_internal.go): stored, never
	// sent to clients.
	internal playerPrefsInternal `json:"-"`
}

const maxPrefString = 200

func checkString(name string, v *string) error {
	if v != nil && len(*v) > maxPrefString {
		return fmt.Errorf("%w: player.%s is too long", ErrInvalidSetting, name)
	}
	return nil
}

// An IANA time zone name ("UTC", "America/Santo_Domingo",
// "America/Argentina/Buenos_Aires", "Etc/GMT+4"), or "" for automatic. Only the
// shape is checked: the TV validates the name against its own time zone data.
func timeZoneName() *regexp.Regexp {
	return regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z0-9_+-]+)*$`)
}

const maxTimeZoneLen = 64

func checkTimeZone(name string, v *string) error {
	if v == nil || *v == "" {
		return nil
	}
	if len(*v) > maxTimeZoneLen || !timeZoneName().MatchString(*v) {
		return fmt.Errorf("%w: player.%s must be a time zone name like America/Santo_Domingo", ErrInvalidSetting, name)
	}
	return nil
}

// checkOneOf accepts nil or one of the allowed values.
func checkOneOf(name string, v *string, allowed ...string) error {
	if v == nil {
		return nil
	}
	for _, a := range allowed {
		if *v == a {
			return nil
		}
	}
	return fmt.Errorf("%w: player.%s must be one of %v", ErrInvalidSetting, name, allowed)
}

func checkInt(name string, v *int, min, max int) error {
	if v != nil && (*v < min || *v > max) {
		return fmt.Errorf("%w: player.%s must be between %d and %d", ErrInvalidSetting, name, min, max)
	}
	return nil
}

func checkFloat(name string, v *float64, min, max float64) error {
	if v != nil && (math.IsNaN(*v) || *v < min || *v > max) {
		return fmt.Errorf("%w: player.%s must be between %g and %g", ErrInvalidSetting, name, min, max)
	}
	return nil
}

func checkObject(name string, raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return fmt.Errorf("%w: player.%s must be a JSON object", ErrInvalidSetting, name)
	}
	return nil
}

// Validate checks types and ranges (the TV app's own limits).
func (p *PlayerPrefs) Validate() error {
	if p == nil {
		return nil
	}
	if err := p.Shared.validate(); err != nil {
		return err
	}
	if t := p.TV; t != nil {
		for _, err := range []error{
			checkString("tv.preferredAudioLanguages", t.PreferredAudioLanguages),
			checkString("tv.preferredSubtitleLanguages", t.PreferredSubtitleLanguages),
			checkString("tv.ignoredSubtitleLabels", t.IgnoredSubtitleLabels),
			checkInt("tv.subtitleFontSize", t.SubtitleFontSize, 10, 120),
			checkInt("tv.skipDurationSec", t.SkipDurationSec, 0, 600),
			checkInt("tv.buttonSeekSec", t.ButtonSeekSec, 1, 600),
			checkInt("tv.doubleTapSeekSec", t.DoubleTapSeekSec, 1, 600),
			checkFloat("tv.speed", t.Speed, 0.25, 4),
			checkFloat("tv.longPressFastForwardSpeed", t.LongPressFastForwardSpeed, 1, 8),
			checkTimeZone("tv.timeZone", t.TimeZone),
		} {
			if err != nil {
				return err
			}
		}
	}
	if w := p.Web; w != nil {
		if err := checkObject("web.videoCore", w.VideoCore); err != nil {
			return err
		}
		if err := checkObject("web.mediaCore", w.MediaCore); err != nil {
			return err
		}
		if err := checkTimeZone("web.timeZone", w.TimeZone); err != nil {
			return err
		}
	}
	return nil
}

// ParsePlayerPrefs reads stored player preferences. Unknown keys are dropped.
func ParsePlayerPrefs(raw json.RawMessage) (*PlayerPrefs, error) {
	ret := &PlayerPrefs{}
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return ret, nil
	}
	if err := json.Unmarshal(raw, ret); err != nil {
		return nil, fmt.Errorf("%w: player preferences: %v", ErrInvalidSetting, err)
	}
	return ret, nil
}

// PlayerPrefsPatch is a partial update: a section that is sent replaces the
// fields it contains (shared and TV: the non-null fields; web: videoCore/mediaCore
// as a whole, timeZone when sent), `"tv": null` / `"web": null` clears that
// section, `"shared": null` clears the shared settings everywhere. The shared
// settings sent in a device section follow the rules in player_shared.go.
type PlayerPrefsPatch map[string]json.RawMessage

// Apply returns cur with the patch applied and its shared section resolved, in the stored form:
// the TV section holds what the TV sent (Resolved adds the shared values to it for reading).
func (patch PlayerPrefsPatch) Apply(cur *PlayerPrefs) (*PlayerPrefs, error) {
	return patch.ApplyAt(cur, time.Now())
}

// ApplyAt is Apply at a given time (a TV's first copy is told apart for a short while).
func (patch PlayerPrefsPatch) ApplyAt(cur *PlayerPrefs, now time.Time) (*PlayerPrefs, error) {
	next := cur.clonePrefs()
	next.resolveShared()
	var before SharedPlayerPrefs
	if next.Shared != nil {
		before = *next.Shared
	}
	var shared sharedPatch
	for key, raw := range patch {
		isNull := string(bytes.TrimSpace(raw)) == "null"
		switch key {
		case "shared":
			if isNull {
				shared.clear = true
				continue
			}
			if err := strictUnmarshal(raw, &shared.explicit); err != nil {
				return nil, fmt.Errorf("%w: player.shared: %v", ErrInvalidSetting, err)
			}
		case "tv":
			if isNull {
				next.TV = nil
				next.internal.TVSeeding = nil
				continue
			}
			var in TVPlayerPrefs
			if err := strictUnmarshal(withoutRetiredTVKeys(raw), &in); err != nil {
				return nil, fmt.Errorf("%w: player.tv: %v", ErrInvalidSetting, err)
			}
			// The TV app sends its whole snapshot (its first copy) when the TV section has none
			// of its settings; the shared fields of that snapshot not received yet are pending.
			seeding := next.internal.activeSeeding(now)
			if !tvHasSyncedSettings(next.TV) {
				seeding = &tvSeeding{Pending: sharedFields(), Since: now.Unix()}
			}
			shared.tvSeeding = seeding
			if next.TV == nil {
				next.TV = &TVPlayerPrefs{}
			}
			mergeTV(next.TV, &in)
			shared.tv = tvShared(&in)
			next.internal.TVSeeding = seeding.without(sentFields(shared.tv))
		case "web":
			if isNull {
				next.Web = nil
				continue
			}
			var in WebPlayerPrefs
			if err := strictUnmarshal(raw, &in); err != nil {
				return nil, fmt.Errorf("%w: player.web: %v", ErrInvalidSetting, err)
			}
			shared.web = webSharedChanges(&in, webShared(next.Web), before)
			if next.Web == nil {
				next.Web = &WebPlayerPrefs{}
			}
			if len(in.VideoCore) > 0 {
				next.Web.VideoCore = in.VideoCore
			}
			if len(in.MediaCore) > 0 {
				next.Web.MediaCore = in.MediaCore
			}
			if in.TimeZone != nil {
				next.Web.TimeZone = in.TimeZone
			}
		default:
			return nil, fmt.Errorf("%w: unknown player section %q", ErrInvalidSetting, key)
		}
	}
	shared.apply(next, before)
	if err := next.Validate(); err != nil {
		return nil, err
	}
	return next, nil
}

// RetiredTVKeys are TV player preferences that became server settings (the subtitle
// translation's variant, quality, gap display, timing correction and "prepare the next
// episode"). A client that still sends them is not refused: they are dropped.
func RetiredTVKeys() []string {
	return []string{"translationTarget", "translationPreset", "translationGapFallback", "autoSyncSubtitles", "prepareNextEpisode"}
}

// withoutRetiredTVKeys removes RetiredTVKeys from a TV section (anything not an object is left
// for the strict decoder to refuse).
func withoutRetiredTVKeys(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	changed := false
	for _, k := range RetiredTVKeys() {
		if _, ok := m[k]; ok {
			delete(m, k)
			changed = true
		}
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

func strictUnmarshal(raw json.RawMessage, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(out)
}

func mergeTV(dst, src *TVPlayerPrefs) {
	if src.PreferredAudioLanguages != nil {
		dst.PreferredAudioLanguages = src.PreferredAudioLanguages
	}
	if src.PreferredSubtitleLanguages != nil {
		dst.PreferredSubtitleLanguages = src.PreferredSubtitleLanguages
	}
	if src.IgnoredSubtitleLabels != nil {
		dst.IgnoredSubtitleLabels = src.IgnoredSubtitleLabels
	}
	if src.ShowSubtitles != nil {
		dst.ShowSubtitles = src.ShowSubtitles
	}
	if src.SubtitleFontSize != nil {
		dst.SubtitleFontSize = src.SubtitleFontSize
	}
	if src.AssRendering != nil {
		dst.AssRendering = src.AssRendering
	}
	if src.AutoPlay != nil {
		dst.AutoPlay = src.AutoPlay
	}
	if src.AutoNextEpisode != nil {
		dst.AutoNextEpisode = src.AutoNextEpisode
	}
	if src.SkipFillerEpisodes != nil {
		dst.SkipFillerEpisodes = src.SkipFillerEpisodes
	}
	if src.AutoSkipOpEd != nil {
		dst.AutoSkipOpEd = src.AutoSkipOpEd
	}
	if src.SkipDurationSec != nil {
		dst.SkipDurationSec = src.SkipDurationSec
	}
	if src.ButtonSeekSec != nil {
		dst.ButtonSeekSec = src.ButtonSeekSec
	}
	if src.DoubleTapSeekSec != nil {
		dst.DoubleTapSeekSec = src.DoubleTapSeekSec
	}
	if src.Speed != nil {
		dst.Speed = src.Speed
	}
	if src.LongPressFastForwardSpeed != nil {
		dst.LongPressFastForwardSpeed = src.LongPressFastForwardSpeed
	}
	if src.TimeZone != nil {
		dst.TimeZone = src.TimeZone
	}
	if src.AutoTranslateSubtitles != nil {
		dst.AutoTranslateSubtitles = src.AutoTranslateSubtitles
	}
}

func (p *PlayerPrefs) clonePrefs() *PlayerPrefs {
	if p == nil {
		return &PlayerPrefs{}
	}
	data, _ := json.Marshal(p)
	var ret PlayerPrefs
	_ = json.Unmarshal(data, &ret)
	return &ret
}
