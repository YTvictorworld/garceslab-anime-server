// Package application holds the profiles module's use cases that need neither HTTP nor the
// database: the single relayed playback lane (this file), the viewer sessions (sessions/), the
// profile export format (importer/) and the avatar catalog (avatars/).
package application

import (
	"context"
	profiles "seanime/internal/modules/profiles/contracts"
	"sync"
	"time"
)

// Profile is the contract's profile (the lane keeps the one that owns it).
type Profile = profiles.Profile

// ErrPlaybackBusy is returned when another profile is using the (single, phase 1)
// playback lane.
var ErrPlaybackBusy = profiles.ErrPlaybackBusy

var _ profiles.PlaybackLane = (*PlaybackLane)(nil)

// laneGrace keeps the lane reserved for its owner right after a playback request,
// while the stream is still being prepared (torrent selection, debrid caching...)
// and no player reports activity yet.
const laneGrace = 90 * time.Second

// PlaybackLane is the single global playback lane of phase 1 (plan §5 Fase 1): one
// playback at a time on the whole server. The profile that starts a playback owns
// the lane, so the progress, continuity and "mark as watching" of the server-side
// players (which run without a request context) go to that profile. Phase 2 turns
// this into one lane per profile.
type PlaybackLane struct {
	mu         sync.RWMutex
	owner      *Profile
	acquiredAt time.Time
	active     func() bool
	onAcquire  func(p *Profile)
	now        func() time.Time
	// capacity (phase 2) fails when the direct viewer sessions of other profiles
	// fill every viewing slot (sessions.Registry.Capacity).
	capacity func(p *Profile, clientID string) error
	// gen counts the times the lane was taken (or renewed): a failed start frees the lane only
	// if nobody took it since (AcquireForStart).
	gen uint64
}

func NewPlaybackLane() *PlaybackLane {
	return &PlaybackLane{now: time.Now}
}

// NewPlaybackLaneAt is NewPlaybackLane on the given clock (the profile service's, tests).
func NewPlaybackLaneAt(now func() time.Time) *PlaybackLane {
	if now == nil {
		now = time.Now
	}
	return &PlaybackLane{now: now}
}

// SetActiveFunc sets the function that reports whether something is playing
// (provided by core: media players, direct stream, playback manager).
func (l *PlaybackLane) SetActiveFunc(f func() bool) {
	l.mu.Lock()
	l.active = f
	l.mu.Unlock()
}

func (l *PlaybackLane) isBusyFor(p *Profile) bool {
	if l.owner == nil && l.acquiredAt.IsZero() {
		return false
	}
	if p != nil && l.owner != nil && l.owner.ID == p.ID {
		return false
	}
	if p == nil && l.owner == nil {
		return false
	}
	if l.now().Sub(l.acquiredAt) < laneGrace {
		return true
	}
	return l.active != nil && l.active()
}

// SetOnAcquire sets a callback run after the lane changes hands or is renewed
// (core pushes the owner's collection to the playback modules).
func (l *PlaybackLane) SetOnAcquire(f func(p *Profile)) {
	l.mu.Lock()
	l.onAcquire = f
	l.mu.Unlock()
}

// SetCapacityFunc sets the phase 2 viewing-slot check (core: the viewer sessions).
func (l *PlaybackLane) SetCapacityFunc(f func(p *Profile, clientID string) error) {
	l.mu.Lock()
	l.capacity = f
	l.mu.Unlock()
}

// Acquire gives the lane to p (nil = a client without profile, whose progress is
// not saved). It fails with ErrPlaybackBusy if another profile is playing.
func (l *PlaybackLane) Acquire(p *Profile) error { return l.AcquireFor(p, "") }

// AcquireFor is Acquire for a client: since phase 2 the relayed lane is one of
// the viewing slots, so it also fails (LANES_FULL) when the direct sessions of
// other profiles and clients take every slot.
func (l *PlaybackLane) AcquireFor(p *Profile, clientID string) error {
	_, _, err := l.acquire(p, clientID)
	return err
}

// AcquireForStart is AcquireFor for a start that can still fail: release frees the lane again
// when the start fails. It does so only if this call took a free lane (a retry while the lane was
// already held, by this device or another of the same profile, keeps it), if nobody took or
// renewed the lane since, and if nothing plays through the server right now. release reports
// whether it freed the lane; calling it more than once is harmless.
func (l *PlaybackLane) AcquireForStart(p *Profile, clientID string) (release func() bool, err error) {
	release, _, err = l.AcquireForStartGen(p, clientID)
	return release, err
}

// AcquireForStartGen implements profiles.PlaybackLane.
func (l *PlaybackLane) AcquireForStartGen(p *Profile, clientID string) (release func() bool, gen uint64, err error) {
	wasFree, gen, err := l.acquire(p, clientID)
	if err != nil {
		return nil, 0, err
	}
	return func() bool {
		if !wasFree {
			return false
		}
		return l.releaseGen(gen)
	}, gen, nil
}

// acquire takes the lane and reports whether it was free before and the acquisition's number.
func (l *PlaybackLane) acquire(p *Profile, clientID string) (wasFree bool, gen uint64, err error) {
	l.mu.RLock()
	capacity := l.capacity
	l.mu.RUnlock()
	if capacity != nil { // outside the lock: the registry asks the lane back
		if err := capacity(p, clientID); err != nil {
			return false, 0, err
		}
	}
	l.mu.Lock()
	if l.isBusyFor(p) {
		l.mu.Unlock()
		return false, 0, ErrPlaybackBusy
	}
	wasFree = !l.heldLocked()
	l.owner = p
	l.acquiredAt = l.now()
	l.gen++
	gen = l.gen
	cb := l.onAcquire
	l.mu.Unlock()
	if cb != nil {
		cb(p)
	}
	return wasFree, gen, nil
}

// heldLocked reports whether a relayed playback holds the lane (ActiveOwner's busy). l.mu held.
func (l *PlaybackLane) heldLocked() bool {
	if l.acquiredAt.IsZero() {
		return false
	}
	if l.now().Sub(l.acquiredAt) < laneGrace {
		return true
	}
	return l.active != nil && l.active()
}

// releaseGen frees the lane if acquisition gen is still the last one and nothing plays through
// the server.
func (l *PlaybackLane) releaseGen(gen uint64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gen != gen || l.acquiredAt.IsZero() {
		return false
	}
	if l.active != nil && l.active() {
		return false
	}
	l.owner = nil
	l.acquiredAt = time.Time{}
	return true
}

// ActiveOwner reports whether a relayed playback holds the lane right now (being
// prepared, or the media core has a session) and the profile that owns it.
func (l *PlaybackLane) ActiveOwner() (*Profile, bool) {
	if l == nil {
		return nil, false
	}
	l.mu.RLock()
	owner, acquiredAt, active := l.owner, l.acquiredAt, l.active
	l.mu.RUnlock()
	if acquiredAt.IsZero() {
		return nil, false
	}
	if l.now().Sub(acquiredAt) < laneGrace {
		return owner, true
	}
	if active != nil && active() {
		return owner, true
	}
	return nil, false
}

// Owner returns the profile that owns the lane (nil if none).
func (l *PlaybackLane) Owner() *Profile {
	if l == nil {
		return nil
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.owner
}

// OwnerID returns the id of the lane owner (0 if none).
func (l *PlaybackLane) OwnerID() int64 {
	if p := l.Owner(); p != nil {
		return p.ID
	}
	return 0
}

// Context returns ctx with the lane owner when ctx has no profile of its own.
// Server-side playback code (no request context) goes through this.
func (l *PlaybackLane) Context(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if profiles.FromContext(ctx) != nil {
		return ctx
	}
	if p := l.Owner(); p != nil {
		return profiles.WithProfile(ctx, p)
	}
	return ctx
}

// ReleaseIfIdle implements profiles.PlaybackLane: the browser that held the lane to play directly
// is gone (its viewer session ended, #100), so the grace kept for a start being prepared doesn't
// apply.
func (l *PlaybackLane) ReleaseIfIdle(p *Profile, gen uint64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.acquiredAt.IsZero() && l.owner == nil {
		return false
	}
	if l.gen != gen {
		// Taken or renewed since (the same profile's TV starting through the relay): it is
		// theirs now, even while it is still being prepared.
		return false
	}
	if (p == nil) != (l.owner == nil) || (p != nil && l.owner.ID != p.ID) {
		return false
	}
	if l.active != nil && l.active() {
		return false
	}
	l.owner = nil
	l.acquiredAt = time.Time{}
	return true
}

// Generation implements profiles.PlaybackLane.
func (l *PlaybackLane) Generation() uint64 {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.gen
}

// ForgetProfile releases the lane if p owns it (profile deleted).
func (l *PlaybackLane) ForgetProfile(id int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.owner != nil && l.owner.ID == id {
		l.owner = nil
		l.acquiredAt = time.Time{}
	}
}
