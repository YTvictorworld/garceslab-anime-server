package profiles

import "time"

const (
	// TrashRetention is how long a deleted profile can be restored before it is purged.
	TrashRetention = 30 * 24 * time.Hour
	// PinLockDuration is how long a profile stays locked after MaxPinFailures wrong PINs.
	PinLockDuration = 5 * time.Minute
	// MaxPinFailures is the number of wrong PINs that lock a profile.
	MaxPinFailures = 5
	// MaxNameLength is the maximum profile name length in characters.
	MaxNameLength = 32
	// MaxTokenTTL is the hard upper bound of a profile session (§3.2).
	MaxTokenTTL = 24 * time.Hour
	// RecentPinSession is how long, after a device entered a profile with its PIN, that device
	// may change the profile's PIN without sending the old one (#101: the TV asks for the PIN to
	// open the profile, then lets you change it).
	RecentPinSession = 10 * time.Minute

	// EnforceEnvVar turns on `401 PROFILE_REQUIRED` for user-data routes.
	// Off by default until the local platform (M2) routes user data per profile.
	EnforceEnvVar = "SEANIME_PROFILES_ENFORCE"
)

type CreateInput struct {
	Name     string  `json:"name"`
	AvatarID string  `json:"avatarId"`
	Color    *string `json:"color,omitempty"`
	Pin      *string `json:"pin,omitempty"` // optional PIN set at creation
}

type UpdateInput struct {
	Name          *string `json:"name,omitempty"`
	AvatarID      *string `json:"avatarId,omitempty"`
	Color         *string `json:"color,omitempty"` // "" clears it
	SortOrder     *int    `json:"sortOrder,omitempty"`
	ScoreFormat   *string `json:"scoreFormat,omitempty"`
	TitleLanguage *string `json:"titleLanguage,omitempty"`
}

// ChangePinInput is a profile's own PIN change (#101).
type ChangePinInput struct {
	// NewPin is the new PIN (4-6 digits); nil or "" removes it.
	NewPin *string
	// CurrentPin is the PIN the profile has now. A profile with a PIN needs it, unless ClientID
	// entered the profile with the PIN less than RecentPinSession ago.
	CurrentPin string
	// ClientID is the device asking (its verified client id).
	ClientID string
}

// PinLockedError carries when the lock ends. errors.Is(err, ErrPinLocked) is true.
type PinLockedError struct{ Until int64 }

func (e *PinLockedError) Error() string        { return ErrPinLocked.Error() }
func (e *PinLockedError) Is(target error) bool { return target == ErrPinLocked }

// ProfileSession is the result of selecting a profile.
type ProfileSession struct {
	ProfileToken string   `json:"profileToken"`
	ExpiresAt    int64    `json:"expiresAt"` // unix seconds
	Profile      *Profile `json:"profile"`
}
