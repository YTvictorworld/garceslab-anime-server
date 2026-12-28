// Package sessions is the contract of the viewer sessions of phase 2
// (docs/features/phase2-direct-play.md): up to Max people watching at the same time, one session
// per client, each playing a debrid link directly on its device. It has the session snapshot and
// its states, the reasons a session ends, the websocket events sent to its client and the
// Registry interface; the profiles module's application/sessions implements it.
package sessions

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrLanesFull is returned (wrapped in *FullError) when every viewing slot is in use.
var ErrLanesFull = errors.New("LANES_FULL")

// ErrNoClientID: a session needs the client id of the device.
var ErrNoClientID = errors.New("VIEWER_NO_CLIENT_ID")

// ErrNotFound: no session with that id.
var ErrNotFound = errors.New("VIEWER_SESSION_NOT_FOUND")

const (
	DefaultMax             = 3
	DefaultDisconnectGrace = 45 * time.Second
	DefaultIdleTimeout     = 15 * time.Minute

	// EnvMaxViewers sets the number of viewing slots (default 3).
	EnvMaxViewers = "SEANIME_MAX_VIEWERS"
	// EnvIdleTimeout sets the idle timeout (Go duration, e.g. "15m").
	EnvIdleTimeout = "SEANIME_VIEWER_IDLE_TIMEOUT"
	// EnvDisconnectGrace sets how long a closed websocket keeps its slot (e.g. "45s").
	EnvDisconnectGrace = "SEANIME_VIEWER_DISCONNECT_GRACE"
)

// Websocket events sent to the owner client only.
const (
	// EventSessionEnded tells a client that the server ended its session
	// (payload: SessionEndedPayload). Not sent when the client stopped it.
	EventSessionEnded = "viewer-session-ended"
	// Upstream's manual tracking events, sent per session.
	EventManualTrackingState   = "playback-manager-manual-tracking-playback-state"
	EventManualTrackingStopped = "playback-manager-manual-tracking-stopped"
)

// FullError is ErrLanesFull with who holds the slots.
type FullError struct {
	Max     int
	Viewers []string // profile names (or "Guest"), sorted
}

func (e *FullError) Error() string {
	msg := fmt.Sprintf("LANES_FULL: All %d viewing slots are in use", e.Max)
	if len(e.Viewers) > 0 {
		msg += " (" + joinNames(e.Viewers) + ")"
	}
	return msg
}

func (e *FullError) Is(target error) bool { return target == ErrLanesFull }

// joinNames lists each name once, with how many slots it holds when more than one ("Erick (2
// devices)"): one profile on two devices takes two slots, but the message named it twice ("All 3
// viewing slots are in use (Erick, Erick and QA2)", #100 test-server run).
func joinNames(all []string) string {
	count := map[string]int{}
	var names []string
	for _, n := range all {
		if count[n] == 0 {
			names = append(names, n)
		}
		count[n]++
	}
	for i, n := range names {
		if c := count[n]; c > 1 {
			names[i] = fmt.Sprintf("%s (%d devices)", n, c)
		}
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// ViewerState is the state of a session.
type ViewerState string

const (
	StatePreparing ViewerState = "preparing" // the server is resolving the debrid link
	StateReady     ViewerState = "ready"     // the link was sent to the client
	StatePlaying   ViewerState = "playing"   // the client's player started (manual tracking)
)

// Reason a session ended.
type Reason string

const (
	ReasonStopped      Reason = "stopped"      // the client stopped it
	ReasonReplaced     Reason = "replaced"     // the same profile started watching on another device
	ReasonDisconnected Reason = "disconnected" // websocket closed for longer than the grace
	ReasonIdle         Reason = "idle"         // no request from the client for the idle timeout
	ReasonAdmin        Reason = "admin"        // stopped from Settings → Profiles
	ReasonFailed       Reason = "failed"       // the debrid link could not be resolved
	ReasonProfileGone  Reason = "profile-gone" // the profile was deleted
	ReasonNewSession   Reason = "new-session"  // the client started another episode
)

// ViewerTracking is the per-session manual progress tracking (upstream's
// playbackmanager manual tracking was global; it is parked, internal/parked/mediaplayers).
type ViewerTracking struct {
	MediaID         int    `json:"mediaId"`
	EpisodeNumber   int    `json:"episodeNumber"`
	MediaTitle      string `json:"mediaTitle"`
	TotalEpisodes   int    `json:"totalEpisodes"`
	CurrentProgress int    `json:"currentProgress"`
}

// ViewerSession is a snapshot of one viewer session.
type ViewerSession struct {
	ID          string          `json:"id"`
	ClientID    string          `json:"-"`
	ProfileID   int64           `json:"profileId"`
	ProfileName string          `json:"profileName"`
	Device      string          `json:"device"`
	MediaID     int             `json:"mediaId"`
	Episode     int             `json:"episodeNumber"`
	MediaTitle  string          `json:"mediaTitle"`
	State       ViewerState     `json:"state"`
	StartedAt   time.Time       `json:"startedAt"`
	LastSeen    time.Time       `json:"lastSeen"`
	Tracking    *ViewerTracking `json:"tracking,omitempty"`
	// Disconnected is set while the client's websocket is closed (grace running).
	Disconnected bool `json:"disconnected"`
	// ReplacedID (server only) is the tracked (playing) session of the same client this one
	// replaced when it started, also through sessions in between that never played (a start
	// restarted twice still names the playback before them). "": none (the client had no
	// session, or it ended for another reason).
	ReplacedID string `json:"-"`
}

// SessionEndedPayload is the payload of EventSessionEnded.
type SessionEndedPayload struct {
	SessionID string `json:"sessionId"`
	Reason    Reason `json:"reason"`
	MediaID   int    `json:"mediaId"`
	Episode   int    `json:"episodeNumber"`
}

// AcquireRequest asks for a slot.
type AcquireRequest struct {
	ClientID    string
	ProfileID   int64 // 0: a client without profile
	ProfileName string
	Device      string
	MediaID     int
	Episode     int
	MediaTitle  string
}

// EventSender is the part of the websocket event manager the registry uses.
type EventSender interface {
	SendEventTo(clientId string, t string, payload interface{}, noLog ...bool)
}

// DeviceLabel is a short, user-facing name for a device from its client
// platform and user agent (shown in "Now watching").
func DeviceLabel(platform, userAgent string) string {
	ua := strings.ToLower(userAgent)
	switch {
	case strings.Contains(ua, "web0s") || strings.Contains(ua, "webos"):
		return "LG TV"
	case strings.Contains(ua, "tizen"):
		return "Samsung TV"
	case strings.Contains(ua, "android"):
		if strings.Contains(ua, "tv") || strings.Contains(ua, "aft") {
			return "Android TV"
		}
		return "Android"
	case strings.Contains(ua, "iphone") || strings.Contains(ua, "ipad"):
		return "iOS"
	}
	switch strings.ToLower(platform) {
	case "denshi":
		return "Desktop app"
	case "mobile":
		return "Mobile app"
	case "web", "":
		if ua != "" {
			return "Browser"
		}
	}
	if platform == "" {
		return "Unknown device"
	}
	return platform
}

// Registry holds the viewer sessions (the profiles module's application/sessions).
type Registry interface {
	// Max returns the number of viewing slots.
	Max() int
	// SetOnRelease runs after a session ends (outside the lock), e.g. to cancel the client's
	// debrid resolve.
	SetOnRelease(f func(s ViewerSession, reason Reason))
	// SetRelayedBusy reports the profile holding the relayed playback lane, which also takes a
	// slot.
	SetRelayedBusy(f func() (int64, string, bool))
	// SetEvents sets where the per-client events go.
	SetEvents(e EventSender)

	// Acquire takes a slot for req.ClientID (LANES_FULL, wrapped in *FullError, when full).
	Acquire(req AcquireRequest) (ViewerSession, error)
	// Capacity fails with LANES_FULL when a new playback of profileID on clientID wouldn't fit.
	Capacity(profileID int64, clientID string) error
	Get(clientID string) (ViewerSession, bool)
	List() []ViewerSession
	Count() int
	// Touch counts a request of clientID (the idle timeout starts again).
	Touch(clientID string)
	SetState(clientID string, mediaID, episode int, state ViewerState) bool
	SetTitle(clientID string, mediaID, episode int, title string)
	// Release ends clientID's session (mediaID/episode > 0: only if it plays that episode).
	Release(clientID string, mediaID, episode int, reason Reason) bool
	// ReleaseByID ends a session by its id (ErrNotFound if there is none).
	ReleaseByID(id string, reason Reason) (ViewerSession, error)
	// ForgetProfile ends the sessions of a deleted profile.
	ForgetProfile(profileID int64)
	// ClientConnected and ClientDisconnected follow the client's websocket (disconnect grace).
	ClientConnected(clientID string)
	ClientDisconnected(clientID string)
	// Run expires idle and disconnected sessions every interval until ctx ends.
	Run(ctx context.Context, interval time.Duration)

	// StartTracking starts the session's manual progress tracking; Tracking and HasTracking
	// read it.
	StartTracking(clientID string, t ViewerTracking) (ViewerSession, bool)
	Tracking(clientID string) (ViewerTracking, bool)
	HasTracking(clientID string) bool
}
