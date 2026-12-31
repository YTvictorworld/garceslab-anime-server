package sqlite

import profiles "seanime/internal/modules/profiles/contracts"

// The contract's types, errors and constants under their old names, so the service reads as
// before the move (refactor step S-12). Other code imports the contract, not these.
type (
	Profile           = profiles.Profile
	ProfileAuditEntry = profiles.ProfileAuditEntry
	ProfilesStatus    = profiles.ProfilesStatus
	CreateInput       = profiles.CreateInput
	UpdateInput       = profiles.UpdateInput
	ProfileSession    = profiles.ProfileSession
	PinLockedError    = profiles.PinLockedError
	ChangePinInput    = profiles.ChangePinInput
)

const (
	TrashRetention   = profiles.TrashRetention
	PinLockDuration  = profiles.PinLockDuration
	MaxPinFailures   = profiles.MaxPinFailures
	MaxNameLength    = profiles.MaxNameLength
	MaxTokenTTL      = profiles.MaxTokenTTL
	RecentPinSession = profiles.RecentPinSession
	MaxLanes         = profiles.MaxLanes
	MaxAuditDetail   = profiles.MaxAuditDetail

	AuditCreate    = profiles.AuditCreate
	AuditUpdate    = profiles.AuditUpdate
	AuditDelete    = profiles.AuditDelete
	AuditRestore   = profiles.AuditRestore
	AuditPurge     = profiles.AuditPurge
	AuditPinSet    = profiles.AuditPinSet
	AuditPinChange = profiles.AuditPinChange
	AuditPinRemove = profiles.AuditPinRemove
	AuditRename    = profiles.AuditRename
	AuditImport    = profiles.AuditImport
	AuditExport    = profiles.AuditExport
)

var (
	ErrProfileRequired = profiles.ErrProfileRequired
	ErrNotFound        = profiles.ErrNotFound
	ErrNameTaken       = profiles.ErrNameTaken
	ErrInvalidName     = profiles.ErrInvalidName
	ErrInvalidAvatar   = profiles.ErrInvalidAvatar
	ErrInvalidColor    = profiles.ErrInvalidColor
	ErrInvalidField    = profiles.ErrInvalidField
	ErrInvalidPin      = profiles.ErrInvalidPin
	ErrPinRequired     = profiles.ErrPinRequired
	ErrWrongPin        = profiles.ErrWrongPin
	ErrPinLocked       = profiles.ErrPinLocked
	ErrDeleted         = profiles.ErrDeleted
	ErrNotDeleted      = profiles.ErrNotDeleted
	ErrInvalidToken    = profiles.ErrInvalidToken
	ErrNoClientID      = profiles.ErrNoClientID
)
