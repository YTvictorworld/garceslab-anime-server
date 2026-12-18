package core

// Garceslab Anime: what the TV updates module (internal/modules/tvupdates) asks before an
// install, which closes the TV app: who may be watching (docs/features/tv-updates.md). Refactor
// step S-09 moved the rest of the TV updates into the module; internal/host passes this to it.

import (
	"seanime/internal/modules/profiles/contracts/sessions"
	tvupdates "seanime/internal/modules/tvupdates/contracts"
)

// tvDeviceLabel is the device label of viewer sessions started from an LG
// webOS TV (sessions.DeviceLabel).
const tvDeviceLabel = "LG TV"

// TVUpdatesPlayback is the playback signal of the TV updates: the viewer sessions and the
// relayed playback lane. Without profiles there are neither, so it never reports a playback.
func (a *App) TVUpdatesPlayback() tvupdates.Playback {
	return tvPlayback{app: a}
}

type tvPlayback struct{ app *App }

// TVViewer: a viewer session (direct play, phase 2) started from an LG TV.
func (p tvPlayback) TVViewer() (string, bool) {
	if p.app == nil {
		return "", false
	}
	if viewers := p.app.ViewerSessions(); viewers != nil {
		for _, s := range viewers.List() {
			if s.Device == tvDeviceLabel {
				return viewerName(s), true
			}
		}
	}
	return "", false
}

// ServerPlayback: the relayed playback lane is in use. The server doesn't record which device
// holds it, so any playback through the server counts.
func (p tvPlayback) ServerPlayback() (string, bool) {
	if p.app == nil {
		return "", false
	}
	if rt := p.app.ProfilesRuntime; rt != nil {
		if owner, busy := rt.Lane.ActiveOwner(); busy {
			name := "Guest"
			if owner != nil && owner.Name != "" {
				name = owner.Name
			}
			return name, true
		}
	}
	return "", false
}

func viewerName(s sessions.ViewerSession) string {
	if s.ProfileName == "" {
		return "Guest"
	}
	return s.ProfileName
}
