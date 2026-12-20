package updater

import (
	"net/http"
	"seanime/internal/events"
	"seanime/internal/util"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
)

// UpdatesDisabled turns off update checks and self-updates in Garceslab Anime
// (a fork of Seanime). Seanime's releases would replace the fork's binary, so
// the updater never looks for them.
const UpdatesDisabled = true

const (
	PatchRelease = "patch"
	MinorRelease = "minor"
	MajorRelease = "major"
)

type (
	Updater struct {
		CurrentVersion      string
		hasCheckedForUpdate bool
		LatestRelease       *Release
		// checkForUpdate and updateChannel are replaced by every settings save
		// (InitOrRefreshModules) while the update check and the self-update read them, so they
		// are atomic (#331: they were plain fields). Read the channel with UpdateChannel.
		checkForUpdate atomic.Bool
		updateChannel  atomic.Pointer[string]
		// disabled is set in Garceslab Anime: the fork doesn't check for or
		// install Seanime releases, so nobody "updates" to upstream by mistake.
		disabled bool

		logger         *zerolog.Logger
		client         *http.Client
		wsEventManager mo.Option[events.WSEventManagerInterface]
		announcements  []Announcement
	}

	Update struct {
		Release        *Release `json:"release,omitempty"`
		CurrentVersion string   `json:"current_version,omitempty"`
		Type           string   `json:"type"`
	}
)

func New(currVersion string, logger *zerolog.Logger, wsEventManager events.WSEventManagerInterface) *Updater {
	ret := &Updater{
		CurrentVersion:      currVersion,
		hasCheckedForUpdate: false,
		disabled:            UpdatesDisabled,

		logger: logger,
		client: &http.Client{
			Timeout: time.Second * 10,
		},
		wsEventManager: mo.None[events.WSEventManagerInterface](),
	}

	ret.checkForUpdate.Store(true)
	ret.SetUpdateChannel("github")

	if wsEventManager != nil {
		ret.wsEventManager = mo.Some[events.WSEventManagerInterface](wsEventManager)
	}

	return ret
}

func (u *Updater) GetLatestUpdate() (*Update, error) {
	if u.disabled || !u.checkForUpdate.Load() {
		return nil, nil
	}

	rl, err := u.GetLatestRelease(u.UpdateChannel())
	if err != nil {
		return nil, err
	}

	if rl == nil || rl.TagName == "" {
		return nil, nil
	}

	if !rl.Released {
		return nil, nil
	}

	newV := strings.TrimPrefix(rl.TagName, "v")
	updateTypeI, shouldUpdate := util.CompareVersion(u.CurrentVersion, newV)
	if !shouldUpdate {
		return nil, nil
	}

	updateType := ""
	if updateTypeI == -1 {
		updateType = PatchRelease
	} else if updateTypeI == -2 {
		updateType = MinorRelease
	} else if updateTypeI == -3 {
		updateType = MajorRelease
	}

	return &Update{
		Release:        rl,
		CurrentVersion: u.CurrentVersion,
		Type:           updateType,
	}, nil
}

func (u *Updater) ShouldRefetchReleases() {
	u.hasCheckedForUpdate = false

	if u.wsEventManager.IsPresent() {
		// Tell the client to send a request to fetch the latest release
		u.wsEventManager.MustGet().SendEvent(events.CheckForUpdates, nil)
	}
}

// IsDisabled reports whether update checks and self-updates are turned off in this build.
func (u *Updater) IsDisabled() bool {
	return u.disabled
}

func (u *Updater) SetEnabled(checkForUpdate bool) {
	u.checkForUpdate.Store(checkForUpdate)
}

// UpdateChannel returns the release channel the update check and the self-update use
// ("github", "seanime" or "seanime_nightly").
func (u *Updater) UpdateChannel() string {
	if channel := u.updateChannel.Load(); channel != nil {
		return *channel
	}
	return ""
}

// SetUpdateChannel replaces the release channel the update check and the self-update use.
func (u *Updater) SetUpdateChannel(channel string) {
	u.updateChannel.Store(&channel)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// GetLatestRelease returns the latest release from the specified channel.
func (u *Updater) GetLatestRelease(channel string) (*Release, error) {
	if u.hasCheckedForUpdate {
		return u.LatestRelease, nil
	}

	fallbackChannel, ok := u.fetchGithubStatus()
	// if github is down, use fallback channel
	if !ok {
		u.SetUpdateChannel(fallbackChannel)
		channel = fallbackChannel
	}

	release, err := u.fetchLatestRelease(channel)
	if err != nil {
		return nil, err
	}

	u.hasCheckedForUpdate = true
	u.LatestRelease = release
	return release, nil
}
