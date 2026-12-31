// Package settings is the contract of the per-profile settings (plan §3.7.3): the overrides of
// the global settings a profile keeps, its player preferences per client, and their rules. The
// profiles module's infrastructure/settings stores them in profiles.db.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// CurrentVersion is profile_settings.version. Version 2 (#101) added the viewer settings that
// were global before (trailers, availability, the streaming preferences), copied once from the
// global values into every profile (the profiles schema's migration 3).
const CurrentVersion = 2

// MaxPlayerPrefsBytes caps the free-form player preferences.
const MaxPlayerPrefsBytes = 16 << 10

var ErrInvalidSetting = errors.New("PROFILE_INVALID_SETTING")

// Library overrides (nil = use the global value).
type ProfileLibraryOverrides struct {
	AutoUpdateProgress    *bool   `json:"autoUpdateProgress,omitempty"`
	AutoPlayNextEpisode   *bool   `json:"autoPlayNextEpisode,omitempty"`
	EnableWatchContinuity *bool   `json:"enableWatchContinuity,omitempty"`
	DefaultPlaybackSource *string `json:"defaultPlaybackSource,omitempty"`
	// #101: viewer settings that were global.
	DisableAnimeCardTrailers *bool `json:"disableAnimeCardTrailers,omitempty"`
	ShowTorrentAvailability  *bool `json:"showTorrentAvailability,omitempty"`
}

// ProfileTorrentstreamOverrides are the torrent streaming preferences of a profile (#101; nil =
// the server's value). The torrent client itself stays a server setting.
type ProfileTorrentstreamOverrides struct {
	AutoSelect          *bool   `json:"autoSelect,omitempty"`
	PreferredResolution *string `json:"preferredResolution,omitempty"`
	IncludeInLibrary    *bool   `json:"includeInLibrary,omitempty"`
}

// ProfileDebridOverrides are the debrid streaming preferences of a profile (#101; nil = the
// server's value). The service, its key and whether it is on stay server settings.
type ProfileDebridOverrides struct {
	StreamAutoSelect             *bool   `json:"streamAutoSelect,omitempty"`
	StreamPreferredResolution    *string `json:"streamPreferredResolution,omitempty"`
	IncludeDebridStreamInLibrary *bool   `json:"includeDebridStreamInLibrary,omitempty"`
}

// Anilist overrides (display preferences; AniList itself is anonymous).
type ProfileAnilistOverrides struct {
	HideAudienceScore  *bool `json:"hideAudienceScore,omitempty"`
	EnableAdultContent *bool `json:"enableAdultContent,omitempty"`
	BlurAdultContent   *bool `json:"blurAdultContent,omitempty"`
}

// ProfileSettings is the JSON stored in profile_settings.value.
type ProfileSettings struct {
	Library *ProfileLibraryOverrides `json:"library,omitempty"`
	Anilist *ProfileAnilistOverrides `json:"anilist,omitempty"`
	// Torrentstream and Debrid are the streaming preferences (#101).
	Torrentstream *ProfileTorrentstreamOverrides `json:"torrentstream,omitempty"`
	Debrid        *ProfileDebridOverrides        `json:"debrid,omitempty"`
	// MarkWatchingOnStart replaces the auto-watching plugin (default on).
	MarkWatchingOnStart *bool `json:"markWatchingOnStart,omitempty"`
	// CompletedAction is the status for a COMPLETED anime when playback starts:
	// "REPEATING" (default) or "CURRENT".
	CompletedAction *string `json:"completedAction,omitempty"`
	// Player is the player preferences per client (PlayerPrefs, player.go).
	Player json.RawMessage `json:"player,omitempty"`
}

// ProfileFields are the settings paths (models.SetSettingsPath syntax) stored per profile.
func ProfileFields() []string {
	return []string{
		"library.autoUpdateProgress",
		"library.autoPlayNextEpisode",
		"library.enableWatchContinuity",
		"library.defaultPlaybackSource",
		"library.disableAnimeCardTrailers",
		"library.showTorrentAvailability",
		"anilist.hideAudienceScore",
		"anilist.enableAdultContent",
		"anilist.blurAdultContent",
		"torrentstream.autoSelect",
		"torrentstream.preferredResolution",
		"torrentstream.includeInLibrary",
		"debrid.streamAutoSelect",
		"debrid.streamPreferredResolution",
		"debrid.includeDebridStreamInLibrary",
	}
}

// StreamResolutions are the preferred stream resolutions a profile can choose ("" = the highest).
// The web sends the number, the TV and older builds the number with "p".
func StreamResolutions() []string {
	return []string{"", "480", "720", "1080", "2160", "480p", "720p", "1080p", "2160p"}
}

func checkResolution(name string, v *string) error {
	if v == nil {
		return nil
	}
	for _, r := range StreamResolutions() {
		if *v == r {
			return nil
		}
	}
	return fmt.Errorf("%w: %s must be one of 480, 720, 1080, 2160 or empty (the highest)", ErrInvalidSetting, name)
}

// IsProfileField reports whether a settings path is stored per profile.
func IsProfileField(path string) bool {
	path = strings.TrimSpace(path)
	for _, f := range ProfileFields() {
		if strings.EqualFold(f, path) {
			return true
		}
	}
	return false
}

// MarkWatching returns the effective auto-watching settings.
func (s *ProfileSettings) MarkWatching() (enabled bool, completedAction string) {
	enabled, completedAction = true, "REPEATING"
	if s == nil {
		return
	}
	if s.MarkWatchingOnStart != nil {
		enabled = *s.MarkWatchingOnStart
	}
	if s.CompletedAction != nil && *s.CompletedAction == "CURRENT" {
		completedAction = "CURRENT"
	}
	return
}

// Validate checks the values.
func (s *ProfileSettings) Validate() error {
	if s == nil {
		return nil
	}
	if s.CompletedAction != nil && *s.CompletedAction != "REPEATING" && *s.CompletedAction != "CURRENT" {
		return fmt.Errorf("%w: completedAction must be REPEATING or CURRENT", ErrInvalidSetting)
	}
	if len(s.Player) > 0 {
		if len(s.Player) > MaxPlayerPrefsBytes {
			return fmt.Errorf("%w: player preferences are too large", ErrInvalidSetting)
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(s.Player, &obj); err != nil {
			return fmt.Errorf("%w: player preferences must be a JSON object", ErrInvalidSetting)
		}
		// Phase 4: typed per-client sections (player.go).
		prefs, err := ParsePlayerPrefs(s.Player)
		if err != nil {
			return err
		}
		if err := prefs.Validate(); err != nil {
			return err
		}
	}
	if s.Library != nil && s.Library.DefaultPlaybackSource != nil && len(*s.Library.DefaultPlaybackSource) > 200 {
		return fmt.Errorf("%w: defaultPlaybackSource is too long", ErrInvalidSetting)
	}
	if t := s.Torrentstream; t != nil {
		if err := checkResolution("torrentstream.preferredResolution", t.PreferredResolution); err != nil {
			return err
		}
	}
	if d := s.Debrid; d != nil {
		if err := checkResolution("debrid.streamPreferredResolution", d.StreamPreferredResolution); err != nil {
			return err
		}
	}
	return nil
}

// SetPath sets one per-profile field from a settings path and a JSON value.
func (s *ProfileSettings) SetPath(path string, value any) error {
	b, isBool := value.(bool)
	str, isStr := value.(string)
	key := strings.ToLower(strings.TrimSpace(path))
	switch key {
	case "library.autoupdateprogress", "library.autoplaynextepisode", "library.enablewatchcontinuity",
		"library.disableanimecardtrailers", "library.showtorrentavailability",
		"anilist.hideaudiencescore", "anilist.enableadultcontent", "anilist.bluradultcontent",
		"torrentstream.autoselect", "torrentstream.includeinlibrary",
		"debrid.streamautoselect", "debrid.includedebridstreaminlibrary":
		if !isBool {
			return fmt.Errorf("%w: %s must be a boolean", ErrInvalidSetting, path)
		}
	case "library.defaultplaybacksource":
		if !isStr {
			return fmt.Errorf("%w: %s must be a string", ErrInvalidSetting, path)
		}
	case "torrentstream.preferredresolution", "debrid.streampreferredresolution":
		if !isStr {
			return fmt.Errorf("%w: %s must be a string", ErrInvalidSetting, path)
		}
		if err := checkResolution(path, &str); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%w: %s is not a profile setting", ErrInvalidSetting, path)
	}
	switch strings.SplitN(key, ".", 2)[0] {
	case "library":
		if s.Library == nil {
			s.Library = &ProfileLibraryOverrides{}
		}
	case "anilist":
		if s.Anilist == nil {
			s.Anilist = &ProfileAnilistOverrides{}
		}
	case "torrentstream":
		if s.Torrentstream == nil {
			s.Torrentstream = &ProfileTorrentstreamOverrides{}
		}
	case "debrid":
		if s.Debrid == nil {
			s.Debrid = &ProfileDebridOverrides{}
		}
	}
	switch key {
	case "library.autoupdateprogress":
		s.Library.AutoUpdateProgress = &b
	case "library.autoplaynextepisode":
		s.Library.AutoPlayNextEpisode = &b
	case "library.enablewatchcontinuity":
		s.Library.EnableWatchContinuity = &b
	case "library.defaultplaybacksource":
		s.Library.DefaultPlaybackSource = &str
	case "library.disableanimecardtrailers":
		s.Library.DisableAnimeCardTrailers = &b
	case "library.showtorrentavailability":
		s.Library.ShowTorrentAvailability = &b
	case "anilist.hideaudiencescore":
		s.Anilist.HideAudienceScore = &b
	case "anilist.enableadultcontent":
		s.Anilist.EnableAdultContent = &b
	case "anilist.bluradultcontent":
		s.Anilist.BlurAdultContent = &b
	case "torrentstream.autoselect":
		s.Torrentstream.AutoSelect = &b
	case "torrentstream.preferredresolution":
		s.Torrentstream.PreferredResolution = &str
	case "torrentstream.includeinlibrary":
		s.Torrentstream.IncludeInLibrary = &b
	case "debrid.streamautoselect":
		s.Debrid.StreamAutoSelect = &b
	case "debrid.streampreferredresolution":
		s.Debrid.StreamPreferredResolution = &str
	case "debrid.includedebridstreaminlibrary":
		s.Debrid.IncludeDebridStreamInLibrary = &b
	}
	return nil
}

// WithDefaults returns a copy of s where every per-profile field s doesn't have takes the value
// of defaults (the profile's own values win). It is how a new profile, and every profile once
// when the viewer settings became per profile (#101), gets the server's values.
func (s *ProfileSettings) WithDefaults(defaults *ProfileSettings) *ProfileSettings {
	ret := s.Clone()
	if defaults == nil {
		return ret
	}
	d := defaults.Clone()
	if d.Library != nil {
		if ret.Library == nil {
			ret.Library = &ProfileLibraryOverrides{}
		}
		l, dl := ret.Library, d.Library
		fill(&l.AutoUpdateProgress, dl.AutoUpdateProgress)
		fill(&l.AutoPlayNextEpisode, dl.AutoPlayNextEpisode)
		fill(&l.EnableWatchContinuity, dl.EnableWatchContinuity)
		fill(&l.DefaultPlaybackSource, dl.DefaultPlaybackSource)
		fill(&l.DisableAnimeCardTrailers, dl.DisableAnimeCardTrailers)
		fill(&l.ShowTorrentAvailability, dl.ShowTorrentAvailability)
	}
	if d.Anilist != nil {
		if ret.Anilist == nil {
			ret.Anilist = &ProfileAnilistOverrides{}
		}
		a, da := ret.Anilist, d.Anilist
		fill(&a.HideAudienceScore, da.HideAudienceScore)
		fill(&a.EnableAdultContent, da.EnableAdultContent)
		fill(&a.BlurAdultContent, da.BlurAdultContent)
	}
	if d.Torrentstream != nil {
		if ret.Torrentstream == nil {
			ret.Torrentstream = &ProfileTorrentstreamOverrides{}
		}
		t, dt := ret.Torrentstream, d.Torrentstream
		fill(&t.AutoSelect, dt.AutoSelect)
		fill(&t.PreferredResolution, dt.PreferredResolution)
		fill(&t.IncludeInLibrary, dt.IncludeInLibrary)
	}
	if d.Debrid != nil {
		if ret.Debrid == nil {
			ret.Debrid = &ProfileDebridOverrides{}
		}
		x, dx := ret.Debrid, d.Debrid
		fill(&x.StreamAutoSelect, dx.StreamAutoSelect)
		fill(&x.StreamPreferredResolution, dx.StreamPreferredResolution)
		fill(&x.IncludeDebridStreamInLibrary, dx.IncludeDebridStreamInLibrary)
	}
	return ret
}

func fill[T any](dst **T, v *T) {
	if *dst == nil && v != nil {
		c := *v
		*dst = &c
	}
}

// Clone returns a deep copy (an empty value for nil).
func (s *ProfileSettings) Clone() *ProfileSettings {
	if s == nil {
		return &ProfileSettings{}
	}
	data, _ := json.Marshal(s)
	var ret ProfileSettings
	_ = json.Unmarshal(data, &ret)
	return &ret
}
