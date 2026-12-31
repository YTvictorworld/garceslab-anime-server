// Package profiles is the contract of the profiles module (internal/modules/profiles): the
// profile and its answers, the error codes the clients match on, the request's profile in a
// context.Context, the playback attribution rule and the interfaces of the profile service, the
// playback lane and the websocket tags. Other modules and the legacy code import only this
// package (as "profiles"); refactor step S-12 moved it here from internal/profiles.
package profiles

import "errors"

// Profile is a local profile. The PIN hash never leaves the server. (The table row is its own
// type in the module's infrastructure.)
type Profile struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	AvatarID       string  `json:"avatarId"`
	Color          *string `json:"color,omitempty"`
	PinHash        *string `json:"-"`
	PinFailed      int     `json:"-"`
	PinLockedUntil *int64  `json:"-"`
	TokenVersion   int64   `json:"-"`
	SortOrder      int     `json:"sortOrder"`
	ScoreFormat    string  `json:"scoreFormat"`
	TitleLanguage  string  `json:"titleLanguage"`
	DeletedAt      *int64  `json:"deletedAt,omitempty"`
	CreatedAt      int64   `json:"createdAt"`
	UpdatedAt      int64   `json:"updatedAt"`
	LastUsedAt     *int64  `json:"lastUsedAt,omitempty"`

	// Computed, not stored.
	HasPin    bool   `json:"hasPin"`
	AvatarURL string `json:"avatarUrl"`
}

// IsDeleted reports whether the profile is in the trash.
func (p *Profile) IsDeleted() bool { return p != nil && p.DeletedAt != nil }

// ProfileAuditEntry is an entry of the profile audit log.
type ProfileAuditEntry struct {
	ID              int64  `json:"id"`
	ActorProfileID  *int64 `json:"actorProfileId,omitempty"`
	TargetProfileID int64  `json:"targetProfileId"`
	TargetName      string `json:"targetName"`
	Action          string `json:"action"`
	// Detail is a short note (old and new name, changed fields, import source).
	Detail    *string `json:"detail,omitempty"`
	CreatedAt int64   `json:"createdAt"`
}

const (
	AuditCreate    = "create"
	AuditUpdate    = "update"
	AuditDelete    = "delete"
	AuditRestore   = "restore"
	AuditPurge     = "purge"
	AuditPinSet    = "pin_set"
	AuditPinChange = "pin_change"
	AuditPinRemove = "pin_remove"
	// Phase 4 (schema v2).
	AuditRename = "rename"
	AuditImport = "import"
	AuditExport = "export"
)

// MaxAuditDetail is the longest detail kept (in characters).
const MaxAuditDetail = 300

// ProfilesStatus is what /api/v1/status exposes about profiles.
type ProfilesStatus struct {
	Enabled    bool `json:"enabled"`
	NeedsSetup bool `json:"needsSetup"`
	MaxLanes   int  `json:"maxLanes"`
	Enforced   bool `json:"enforced"`
}

// MaxLanes is the number of simultaneous playbacks the server will support (phase 2).
const MaxLanes = 3

// Error codes returned to clients. They are stable strings the clients match on.
var (
	ErrProfileRequired = errors.New("PROFILE_REQUIRED")
	ErrNotFound        = errors.New("PROFILE_NOT_FOUND")
	ErrNameTaken       = errors.New("PROFILE_NAME_TAKEN")
	ErrInvalidName     = errors.New("PROFILE_INVALID_NAME")
	ErrInvalidAvatar   = errors.New("PROFILE_INVALID_AVATAR")
	ErrInvalidColor    = errors.New("PROFILE_INVALID_COLOR")
	ErrInvalidField    = errors.New("PROFILE_INVALID_FIELD")
	ErrInvalidPin      = errors.New("PROFILE_INVALID_PIN") // malformed PIN (not 4-6 digits)
	ErrPinRequired     = errors.New("PROFILE_PIN_REQUIRED")
	ErrWrongPin        = errors.New("PROFILE_WRONG_PIN")
	ErrPinLocked       = errors.New("PROFILE_PIN_LOCKED")
	ErrDeleted         = errors.New("PROFILE_DELETED")
	ErrNotDeleted      = errors.New("PROFILE_NOT_DELETED")
	ErrInvalidToken    = errors.New("PROFILE_INVALID_TOKEN")
	ErrNoClientID      = errors.New("PROFILE_NO_CLIENT_ID")
	// ErrNotYours: a profile's name, avatar and PIN can only be changed from a session of that
	// profile (#101).
	ErrNotYours = errors.New("PROFILE_NOT_YOURS")
	// ErrPlaybackBusy is returned when another profile is using the (single, phase 1) playback
	// lane.
	ErrPlaybackBusy = errors.New("PLAYBACK_BUSY")
)

// ErrAnilistLoginDisabled is the answer to an AniList login while the server has profiles: profiles
// never log in to AniList (plan §3.4.3). Refactor step S-19 (b) moved it here from internal/core,
// so the login route (the security module's) can answer with it; core uses the same error.
var ErrAnilistLoginDisabled = errors.New("profiles don't use AniList accounts: AniList is only used anonymously")
