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

// CurrentVersion is profile_settings.version.
const CurrentVersion = 1

// MaxPlayerPrefsBytes caps the free-form player preferences.
const MaxPlayerPrefsBytes = 16 << 10

var ErrInvalidSetting = errors.New("PROFILE_INVALID_SETTING")

// Library overrides (nil = use the global value).
type ProfileLibraryOverrides struct {
	AutoUpdateProgress    *bool   `json:"autoUpdateProgress,omitempty"`
	AutoPlayNextEpisode   *bool   `json:"autoPlayNextEpisode,omitempty"`
	EnableWatchContinuity *bool   `json:"enableWatchContinuity,omitempty"`
	DefaultPlaybackSource *string `json:"defaultPlaybackSource,omitempty"`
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
		"anilist.hideAudienceScore",
		"anilist.enableAdultContent",
		"anilist.blurAdultContent",
	}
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
	return nil
}

// SetPath sets one per-profile field from a settings path and a JSON value.
func (s *ProfileSettings) SetPath(path string, value any) error {
	b, isBool := value.(bool)
	str, isStr := value.(string)
	switch strings.ToLower(strings.TrimSpace(path)) {
	case "library.autoupdateprogress", "library.autoplaynextepisode", "library.enablewatchcontinuity",
		"anilist.hideaudiencescore", "anilist.enableadultcontent", "anilist.bluradultcontent":
		if !isBool {
			return fmt.Errorf("%w: %s must be a boolean", ErrInvalidSetting, path)
		}
	case "library.defaultplaybacksource":
		if !isStr {
			return fmt.Errorf("%w: %s must be a string", ErrInvalidSetting, path)
		}
	default:
		return fmt.Errorf("%w: %s is not a profile setting", ErrInvalidSetting, path)
	}
	if s.Library == nil {
		s.Library = &ProfileLibraryOverrides{}
	}
	if s.Anilist == nil {
		s.Anilist = &ProfileAnilistOverrides{}
	}
	switch strings.ToLower(strings.TrimSpace(path)) {
	case "library.autoupdateprogress":
		s.Library.AutoUpdateProgress = &b
	case "library.autoplaynextepisode":
		s.Library.AutoPlayNextEpisode = &b
	case "library.enablewatchcontinuity":
		s.Library.EnableWatchContinuity = &b
	case "library.defaultplaybacksource":
		s.Library.DefaultPlaybackSource = &str
	case "anilist.hideaudiencescore":
		s.Anilist.HideAudienceScore = &b
	case "anilist.enableadultcontent":
		s.Anilist.EnableAdultContent = &b
	case "anilist.bluradultcontent":
		s.Anilist.BlurAdultContent = &b
	}
	return nil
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
