// Package profilews routes websocket events per profile (plan §3.7.1, §3.7.2).
// Connections are tagged with the profile of their client (from the /events
// ?profile= token and from every authenticated HTTP request of the same client id),
// and ProfileWS sends "broadcast" events only to the clients of one profile.
package profilews

import (
	"seanime/internal/events"
	profiles "seanime/internal/modules/profiles/contracts"
	"sort"
	"sync"
	"time"
)

var _ profiles.ConnectionTags = (*Tags)(nil)

// Tags maps websocket client ids to profiles.
type Tags struct {
	mu   sync.RWMutex
	byID map[string]int64
	// Garceslab Anime (#397): when each client was last tagged, to forget the clients that are gone
	// (each web tab is a client id of its own, so one is made for every tab opened).
	taggedAt  map[string]time.Time
	lastPrune time.Time
	// connected lists the clients with an open websocket (nil: none known, nothing is pruned).
	connected func() []string
	now       func() time.Time
}

const (
	// TagIdle is how long a client that isn't connected keeps its tag after it was last tagged
	// (every request of a client with a profile tags it again). A profile session lasts at most
	// 24 hours, so a client not seen for longer has none to route events to.
	TagIdle = 24 * time.Hour
	// tagPruneEvery is how often Tag looks for clients to forget.
	tagPruneEvery = time.Hour
)

// NewTags returns tags that are never pruned (tests, no websocket).
func NewTags() *Tags { return NewTagsWith(nil, nil) }

// NewTagsWith returns tags that forget, at most once an hour while tagging, the clients without
// an open websocket (connected) that weren't tagged for TagIdle. now is the clock (nil: time.Now).
func NewTagsWith(connected func() []string, now func() time.Time) *Tags {
	if now == nil {
		now = time.Now
	}
	return &Tags{byID: map[string]int64{}, taggedAt: map[string]time.Time{}, connected: connected, now: now}
}

// Tag records that clientID uses profileID (0 untags).
func (t *Tags) Tag(clientID string, profileID int64) {
	if clientID == "" {
		return
	}
	now := t.now()
	var connected []string
	pruneDue := t.connected != nil && t.pruneDue(now)
	if pruneDue {
		connected = t.connected() // outside the lock: it asks the websocket manager
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if pruneDue {
		t.pruneLocked(now, connected)
	}
	if profileID <= 0 {
		delete(t.byID, clientID)
		delete(t.taggedAt, clientID)
		return
	}
	t.byID[clientID] = profileID
	t.taggedAt[clientID] = now
}

func (t *Tags) pruneDue(now time.Time) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return now.Sub(t.lastPrune) >= tagPruneEvery
}

// pruneLocked forgets the clients not connected and not tagged for TagIdle. t.mu must be held.
func (t *Tags) pruneLocked(now time.Time, connected []string) {
	if now.Sub(t.lastPrune) < tagPruneEvery {
		return // another Tag pruned meanwhile
	}
	t.lastPrune = now
	open := make(map[string]struct{}, len(connected))
	for _, id := range connected {
		open[id] = struct{}{}
	}
	for id := range t.byID {
		if _, ok := open[id]; ok {
			continue
		}
		if now.Sub(t.taggedAt[id]) >= TagIdle {
			delete(t.byID, id)
			delete(t.taggedAt, id)
		}
	}
}

// Len is the number of tagged clients.
func (t *Tags) Len() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.byID)
}

// Untag forgets a client (logout, profile deleted).
func (t *Tags) Untag(clientID string) { t.Tag(clientID, 0) }

// UntagProfile forgets every client of a profile.
func (t *Tags) UntagProfile(profileID int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, p := range t.byID {
		if p == profileID {
			delete(t.byID, id)
			delete(t.taggedAt, id)
		}
	}
}

// ProfileOf returns the profile of a client (0 if unknown).
func (t *Tags) ProfileOf(clientID string) int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.byID[clientID]
}

// ClientsOf returns the connected clients of a profile, among connected.
func (t *Tags) ClientsOf(profileID int64, connected []string) []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	ret := make([]string, 0)
	for _, id := range connected {
		if profileID > 0 && t.byID[id] == profileID {
			ret = append(ret, id)
		}
	}
	sort.Strings(ret)
	return ret
}

// ProfileWS implements events.WSEventManagerInterface for the components of one
// profile (or of the playback lane): SendEvent goes only to that profile's
// clients. Targeted events and client event subscriptions are passed through.
type ProfileWS struct {
	base    events.WSEventManagerInterface
	tags    *Tags
	profile func() int64
	// BroadcastWithoutProfile sends to everyone when profile() is 0 (a playback
	// started by a client without profile carries no profile data).
	BroadcastWithoutProfile bool
}

var _ events.WSEventManagerInterface = (*ProfileWS)(nil)

// New returns a ProfileWS for the profile returned by profile (evaluated on each event).
func New(base events.WSEventManagerInterface, tags *Tags, profile func() int64) *ProfileWS {
	return &ProfileWS{base: base, tags: tags, profile: profile}
}

// ForProfile returns a ProfileWS bound to a fixed profile.
func ForProfile(base events.WSEventManagerInterface, tags *Tags, profileID int64) *ProfileWS {
	return New(base, tags, func() int64 { return profileID })
}

func (w *ProfileWS) SendEvent(t string, payload interface{}) {
	pid := w.profile()
	if pid <= 0 {
		if w.BroadcastWithoutProfile {
			w.base.SendEvent(t, payload)
		}
		return
	}
	for _, id := range w.tags.ClientsOf(pid, w.base.GetClientIds()) {
		w.base.SendEventTo(id, t, payload, true)
	}
}

func (w *ProfileWS) SendEventTo(clientId string, t string, payload interface{}, noLog ...bool) {
	w.base.SendEventTo(clientId, t, payload, noLog...)
}

func (w *ProfileWS) GetClientIds() []string { return w.base.GetClientIds() }

func (w *ProfileWS) GetClientPlatform(clientId string) string {
	return w.base.GetClientPlatform(clientId)
}

func (w *ProfileWS) SubscribeToClientEvents(id string) *events.ClientEventSubscriber {
	return w.base.SubscribeToClientEvents(id)
}

func (w *ProfileWS) SubscribeToClientNativePlayerEvents(id string) *events.ClientEventSubscriber {
	return w.base.SubscribeToClientNativePlayerEvents(id)
}

func (w *ProfileWS) SubscribeToClientVideoCoreEvents(id string) *events.ClientEventSubscriber {
	return w.base.SubscribeToClientVideoCoreEvents(id)
}

func (w *ProfileWS) SubscribeToClientMpvCoreEvents(id string) *events.ClientEventSubscriber {
	return w.base.SubscribeToClientMpvCoreEvents(id)
}

func (w *ProfileWS) SubscribeToClientNakamaEvents(id string) *events.ClientEventSubscriber {
	return w.base.SubscribeToClientNakamaEvents(id)
}

func (w *ProfileWS) SubscribeToClientPlaylistEvents(id string) *events.ClientEventSubscriber {
	return w.base.SubscribeToClientPlaylistEvents(id)
}

func (w *ProfileWS) UnsubscribeFromClientEvents(id string) {
	w.base.UnsubscribeFromClientEvents(id)
}
