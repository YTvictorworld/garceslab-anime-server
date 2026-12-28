package settings

// Garceslab Anime (#393, third review of #396): bookkeeping kept with a profile's player
// preferences for the shared section, never shown to clients (Resolved drops it; the field is
// unexported, so the generated API types don't have it).
//
//   - tvSeeding: a TV app is sending its whole snapshot as its first copy (it does when the
//     profile's TV section has none of its settings), possibly in two requests. Pending lists the
//     shared fields of that snapshot not received yet; only those are first copies, and only for
//     tvSeedingWindow (a request that never arrives doesn't make the TV's later changes look like
//     a first copy forever).
//   - origins: which device each shared value came from ("tv", "web", or "shared" for a value a
//     new client wrote), so a value is ranked against that device's defaults.

import (
	"encoding/json"
	"slices"
	"time"
)

const tvSeedingWindow = 2 * time.Minute

// The shared fields, by their JSON names.
const (
	fieldSubtitleLanguages = "preferredSubtitleLanguages"
	fieldAudioLanguages    = "preferredAudioLanguages"
	fieldSkipFiller        = "skipFillerEpisodes"
	fieldTimeZone          = "timeZone"
)

func sharedFields() []string {
	return []string{fieldSubtitleLanguages, fieldAudioLanguages, fieldSkipFiller, fieldTimeZone}
}

// Where a shared value came from.
const (
	originTV     = "tv"
	originWeb    = "web"
	originShared = "shared"
)

type playerPrefsInternal struct {
	TVSeeding *tvSeeding        `json:"tvSeeding,omitempty"`
	Origins   map[string]string `json:"origins,omitempty"`
}

type tvSeeding struct {
	Pending []string `json:"pending"`
	Since   int64    `json:"since"`
}

func (in *playerPrefsInternal) isEmpty() bool {
	return in.TVSeeding == nil && len(in.Origins) == 0
}

// activeSeeding is the TV's seeding still in its window, or nil.
func (in *playerPrefsInternal) activeSeeding(now time.Time) *tvSeeding {
	s := in.TVSeeding
	if s == nil || len(s.Pending) == 0 || now.Sub(time.Unix(s.Since, 0)) > tvSeedingWindow || now.Unix() < s.Since {
		return nil
	}
	return s
}

func (s *tvSeeding) pending(field string) bool {
	return s != nil && slices.Contains(s.Pending, field)
}

func (in *playerPrefsInternal) setOrigin(field, origin string) {
	if in.Origins == nil {
		in.Origins = map[string]string{}
	}
	in.Origins[field] = origin
}

const internalJSONKey = "garceslabInternal"

// MarshalJSON writes the preferences with the bookkeeping when there is any (the stored form;
// what clients get comes from Resolved, which has none).
func (p PlayerPrefs) MarshalJSON() ([]byte, error) {
	type plain PlayerPrefs
	if p.internal.isEmpty() {
		return json.Marshal(plain(p))
	}
	in := p.internal
	return json.Marshal(struct {
		plain
		Internal *playerPrefsInternal `json:"garceslabInternal"`
	}{plain(p), &in})
}

// UnmarshalJSON reads the preferences and their bookkeeping.
func (p *PlayerPrefs) UnmarshalJSON(data []byte) error {
	type plain PlayerPrefs
	aux := struct {
		*plain
		Internal *playerPrefsInternal `json:"garceslabInternal"`
	}{plain: (*plain)(p)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	p.internal = playerPrefsInternal{}
	if aux.Internal != nil {
		p.internal = *aux.Internal
	}
	return nil
}

// tvHasSyncedSettings: the TV section has any of the settings TV apps send (a TV app has synced
// it). autoTranslateSubtitles alone doesn't count: TV apps don't send it in their snapshot.
func tvHasSyncedSettings(t *TVPlayerPrefs) bool {
	if t == nil {
		return false
	}
	c := *t
	c.AutoTranslateSubtitles = nil
	return c != (TVPlayerPrefs{})
}

// ForClients is s as clients get it (the profile settings answer, the profile export): the player
// preferences without their bookkeeping.
func (s *ProfileSettings) ForClients() *ProfileSettings {
	if s == nil || len(s.Player) == 0 {
		return s
	}
	c := *s
	c.Player = WithoutPlayerBookkeeping(s.Player)
	return &c
}

// WithoutPlayerBookkeeping is raw player preferences without the bookkeeping (also applied to a
// raw value a client sends, so a client can't set it).
func WithoutPlayerBookkeeping(raw json.RawMessage) json.RawMessage {
	return withoutKeys(raw, internalJSONKey)
}
