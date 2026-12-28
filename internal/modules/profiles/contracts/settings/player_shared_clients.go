package settings

// Garceslab Anime (#393): earlier test builds of the shared section stored a private
// bookkeeping key ("garceslabInternal") with the player preferences. Nothing reads it any more:
// reading the preferences drops unknown keys, the next save leaves it out, and the raw value
// clients can see (the profile settings answer, the profile export) has it removed, whatever its
// case. A raw value a client sends can't bring it back either.

import (
	"encoding/json"
	"strings"
)

const leftoverBookkeepingKey = "garceslabInternal"

// ForClients is s as clients get it (the profile settings answer, the profile export).
func (s *ProfileSettings) ForClients() *ProfileSettings {
	if s == nil || len(s.Player) == 0 {
		return s
	}
	c := *s
	c.Player = WithoutPlayerBookkeeping(s.Player)
	return &c
}

// WithoutPlayerBookkeeping is raw player preferences without the leftover bookkeeping key (any
// case; raw unchanged when it has none or isn't an object).
func WithoutPlayerBookkeeping(raw json.RawMessage) json.RawMessage {
	obj := rawObject(raw)
	if obj == nil {
		return raw
	}
	changed := false
	for k := range obj {
		if strings.EqualFold(k, leftoverBookkeepingKey) {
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
