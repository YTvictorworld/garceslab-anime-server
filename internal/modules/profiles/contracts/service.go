package profiles

import "context"

// Service is the profile manager: the profiles, their PINs and session tokens, and the device a
// client last used each profile on. The module's infrastructure implements it on profiles.db.
type Service interface {
	// Enforced reports whether user-data routes need a profile (SEANIME_PROFILES_ENFORCE).
	Enforced() bool
	// Status returns the profiles block of /api/v1/status.
	Status(ctx context.Context) ProfilesStatus
	// ActiveProfileIDs returns the ids of the profiles that aren't in the trash, in id order.
	ActiveProfileIDs(ctx context.Context) ([]int64, error)

	// List returns the active profiles (and the trash if includeDeleted) for the selector.
	List(ctx context.Context, includeDeleted bool) ([]*Profile, error)
	// Get returns a profile, including deleted ones (ErrNotFound if there is none).
	Get(ctx context.Context, id int64) (*Profile, error)
	Create(ctx context.Context, in CreateInput) (*Profile, error)
	Update(ctx context.Context, id int64, in UpdateInput) (*Profile, error)
	// Delete moves a profile to the trash; Restore takes it out.
	Delete(ctx context.Context, id int64) error
	Restore(ctx context.Context, id int64) (*Profile, error)
	// SetPin sets, changes or removes (nil or "") the PIN; any change closes the profile's
	// sessions.
	SetPin(ctx context.Context, id int64, pin *string) error
	// ChangePin is a profile's own PIN change (#101): a profile with a PIN needs the current PIN
	// (wrong: ErrWrongPin, counted towards the lock) or a session the device opened with the PIN
	// less than RecentPinSession ago (else ErrPinRequired). Then it is SetPin.
	ChangePin(ctx context.Context, id int64, in ChangePinInput) error

	// Select checks the PIN and issues a session token bound to clientID.
	Select(ctx context.Context, id int64, pin string, clientID, platform string) (*ProfileSession, error)
	// Resolve validates a session token for clientID and returns its profile.
	Resolve(ctx context.Context, token, clientID string) (*Profile, error)
	// Logout forgets the device <-> profile link of this client.
	Logout(ctx context.Context, clientID string) error
	// TouchDevice records that clientID is using profileID (throttled).
	TouchDevice(ctx context.Context, clientID string, profileID int64, platform string)

	// AuditLog returns the latest audit entries, newest first.
	AuditLog(ctx context.Context, limit int) ([]*ProfileAuditEntry, error)
	// RecordAudit adds an entry for something done to a profile outside the service (imports,
	// exports); a failure is logged, never returned.
	RecordAudit(ctx context.Context, target *Profile, action, detail string)
}

// PlaybackLane is the single relayed playback lane of phase 1: one server-side playback at a
// time, owned by the profile that started it, so the players that run without a request context
// save their progress to that profile. Since phase 2 it is one of the viewing slots.
type PlaybackLane interface {
	// AcquireFor takes the lane for p (nil: a client without a profile) on clientID's behalf:
	// ErrPlaybackBusy when another profile holds it, LANES_FULL when the viewer sessions of
	// others take every slot.
	AcquireFor(p *Profile, clientID string) error
	// AcquireForStart is AcquireFor for a start that can still fail: release frees the lane
	// again, only if this call took it while it was free and nobody took it since (true when it
	// did).
	AcquireForStart(p *Profile, clientID string) (release func() bool, err error)
	// AcquireForStartGen is AcquireForStart that also returns the lane's generation this call
	// took (for ReleaseIfIdle: read afterwards, another start could have renewed it already).
	AcquireForStartGen(p *Profile, clientID string) (release func() bool, gen uint64, err error)
	// ActiveOwner reports whether a relayed playback holds the lane right now, and its owner.
	ActiveOwner() (*Profile, bool)
	// Owner returns the profile that owns the lane (nil if none); OwnerID its id (0).
	Owner() *Profile
	OwnerID() int64
	// Context returns ctx with the lane owner when ctx has no profile of its own.
	Context(ctx context.Context) context.Context
	// ForgetProfile releases the lane if the profile owns it (profile deleted).
	ForgetProfile(id int64)
	// ReleaseIfIdle releases the lane if p (nil: no profile) owns it, nobody took or renewed it
	// since generation gen and nothing plays through the server, also within the grace after it
	// was taken (its holder is gone), and reports whether it did.
	ReleaseIfIdle(p *Profile, gen uint64) bool
	// Generation counts the times the lane was taken or renewed (a release that waits checks
	// nobody took it since).
	Generation() uint64

	// SetActiveFunc sets what reports whether something is playing (the media core).
	SetActiveFunc(f func() bool)
	// SetOnAcquire is called after the lane changes hands.
	SetOnAcquire(f func(p *Profile))
	// SetCapacityFunc is asked before the lane is taken (the viewer sessions' slots).
	SetCapacityFunc(f func(p *Profile, clientID string) error)
}

// ConnectionTags maps the websocket connections (by client id) to the profile they use, so
// per-profile events reach only that profile's devices.
type ConnectionTags interface {
	// Tag sets the profile of clientID's connections (0 removes it); Untag removes it.
	Tag(clientID string, profileID int64)
	Untag(clientID string)
	// UntagProfile removes every connection of a profile (profile deleted).
	UntagProfile(profileID int64)
}
