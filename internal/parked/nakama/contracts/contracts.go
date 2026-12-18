// Package contracts keeps the types of Nakama (watch together), a parked feature (see
// ../README.md): the status the web listened to, the answers of its routes and the watch party
// session. They keep their TypeScript names (Nakama_*), so the web and the TV app compile
// unchanged. Nothing fills them any more.
package contracts

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/player"
	"seanime/internal/releases/localfile"
	"seanime/internal/torrentstream"
	"time"
)

// Nakama is what the feature offered the rest of the server: connecting to another server (the
// host) to watch its library, sharing this server's library as a host, and watch parties. The
// switched-off implementation (the module's Nakama) returns ErrParked from every call.
type Nakama interface {
	// ConnectToHost connects to the host server set in the Nakama settings.
	ConnectToHost(ctx context.Context) error
	// HostAnimeLibrary returns the host's shared library (local files and lists).
	HostAnimeLibrary(ctx context.Context) (*NakamaAnimeLibrary, error)
	// CreateWatchParty starts a watch party with the connected peers.
	CreateWatchParty(ctx context.Context, settings *WatchPartySessionSettings) error
	// Status returns the connections and the watch party.
	Status(ctx context.Context) (*NakamaStatus, error)
}

type ConnectionMode string

const (
	ConnectionModeDirect ConnectionMode = "direct" // H2P using Websockets
	ConnectionModeRooms  ConnectionMode = "rooms"  // Using the Seanime Rooms relay API
)

// HostConnectionStatus represents the status of the host connection
type HostConnectionStatus struct {
	Connected      bool           `json:"connected"`
	Authenticated  bool           `json:"authenticated"`
	URL            string         `json:"url"`
	LastPing       time.Time      `json:"lastPing"`
	PeerId         string         `json:"peerId"`
	Username       string         `json:"username"`
	ConnectionMode ConnectionMode `json:"connectionMode"`
}

// NakamaStatus represents the overall status of Nakama connections
type NakamaStatus struct {
	IsHost                   bool                  `json:"isHost"`
	ConnectedPeers           []string              `json:"connectedPeers"`
	IsConnectedToHost        bool                  `json:"isConnectedToHost"`
	HostConnectionStatus     *HostConnectionStatus `json:"hostConnectionStatus"`
	CurrentWatchPartySession *WatchPartySession    `json:"currentWatchPartySession"`
	ConnectionMode           ConnectionMode        `json:"connectionMode"`
	CurrentRoom              *Room                 `json:"currentRoom,omitempty"` // Current room if in rooms mode
}

// MessageResponse represents a response to message sending requests
type MessageResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// Room represents a Seanime Rooms relay room
type Room struct {
	ID          string    `json:"roomId"`
	HostWsUrl   string    `json:"hostWsUrl"`
	PeerJoinUrl string    `json:"peerJoinUrl"`
	CreatedAt   time.Time `json:"createdAt"`
	ExpiresAt   time.Time `json:"expiresAt"`
	Password    string    `json:"-"` // Not returned by API, kept for reconnection
}

type WatchPartySession struct {
	ID               string                                   `json:"id"`
	Participants     map[string]*WatchPartySessionParticipant `json:"participants"`
	Settings         *WatchPartySessionSettings               `json:"settings"`
	CreatedAt        time.Time                                `json:"createdAt"`
	CurrentMediaInfo *WatchPartySessionMediaInfo              `json:"currentMediaInfo"` // can be nil if not set
	// Whether this session is in relay mode
	// In this case, the host will act as a relay server and relay status from the origin (a chosen peer) to all other peers
	IsRelayMode bool `json:"isRelayMode"`
	// Whether this session is using the Seanime Watch Party Rooms API
	// In this case, the host will broadcast playback status via a  relay server
	IsRoom bool `json:"isRoom"`
}

type WatchPartySessionParticipant struct {
	ID         string    `json:"id"`       // PeerID (UUID) for unique identification
	Username   string    `json:"username"` // Display name
	IsHost     bool      `json:"isHost"`
	CanControl bool      `json:"canControl"`
	IsReady    bool      `json:"isReady"`
	LastSeen   time.Time `json:"lastSeen"`
	Latency    int64     `json:"latency"` // in milliseconds
	// Player settings
	UseDenshiPlayer bool `json:"useDenshiPlayer"` // Whether this participant uses Denshi player
	// Buffering state
	IsBuffering    bool                      `json:"isBuffering"`
	BufferHealth   float64                   `json:"bufferHealth"`             // 0.0 to 1.0, how much buffer is available
	PlaybackStatus *WatchPartyPlaybackStatus `json:"playbackStatus,omitempty"` // Current playback status
	// Relay mode
	IsRelayOrigin bool `json:"isRelayOrigin"` // Whether this peer is the origin for relay mode
}

type WatchPartyStreamType string

const (
	WatchPartyStreamTypeFile         WatchPartyStreamType = "file"
	WatchPartyStreamTypeTorrent      WatchPartyStreamType = "torrent"
	WatchPartyStreamTypeDebrid       WatchPartyStreamType = "debrid"
	WatchPartyStreamTypeOnlinestream WatchPartyStreamType = "onlinestream"
)

type WatchPartySessionMediaInfo struct {
	MediaId       int                  `json:"mediaId"`
	EpisodeNumber int                  `json:"episodeNumber"`
	AniDBEpisode  string               `json:"aniDbEpisode"`
	StreamType    WatchPartyStreamType `json:"streamType"`
	LocalFilePath string               `json:"localFilePath"` // Path to local file if StreamType is file
	Media         *anilist.BaseAnime   `json:"media,omitempty"`
	// OnlinestreamParams used by peers to start the same stream
	OnlinestreamParams *player.OnlinestreamParams `json:"onlinestreamParams,omitempty"`
	// OnlinestreamParams used by peers to start the same stream
	TorrentStreamParams *torrentstream.StartStreamOptions `json:"torrentStreamParams,omitempty"`
}

type WatchPartySessionSettings struct {
	SyncThreshold     float64 `json:"syncThreshold"`     // Seconds of desync before forcing sync
	MaxBufferWaitTime int     `json:"maxBufferWaitTime"` // Max time to wait for buffering peers (seconds)
}

type WatchPartyPlaybackStatus struct {
	Paused      bool    `json:"paused"`
	CurrentTime float64 `json:"currentTime"` // in seconds
	Duration    float64 `json:"duration"`    // in seconds
}

type (
	NakamaAnimeLibrary struct {
		LocalFiles      []*localfile.LocalFile   `json:"localFiles"`
		AnimeCollection *anilist.AnimeCollection `json:"animeCollection"`
	}

	NakamaCustomSourceMap map[int]string

	NakamaLocalFiles struct {
		LocalFiles []*localfile.LocalFile `json:"localFiles"`
		// CustomSourceMap maps a generated ID to custom source extension ID
		CustomSourceMap NakamaCustomSourceMap `json:"customSourceMap"`
	}
)
