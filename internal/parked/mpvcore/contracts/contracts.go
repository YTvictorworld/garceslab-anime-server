// Package contracts keeps the types of the mpv core, a parked feature (see ../README.md): the
// events the desktop app's embedded mpv player and the server exchanged, and the InSight
// character data. They keep their TypeScript names (MpvCore_*), so the web compiles unchanged.
// Nothing sends or fills them any more.
package contracts

import "context"

// InSight looks up character details for the player's InSight panel. The switched-off
// implementation (the module's InSight) returns ErrParked.
type InSight interface {
	GetCharacterInfo(ctx context.Context, malID int) (*InSightCharacterDetails, error)
}

type ClientEventType string

const (
	ClientEventPlaybackLoaded       ClientEventType = "playback-loaded"
	ClientEventLoadedMetadata       ClientEventType = "loaded-metadata"
	ClientEventCanPlay              ClientEventType = "can-play"
	ClientEventPaused               ClientEventType = "paused"
	ClientEventResumed              ClientEventType = "resumed"
	ClientEventStatus               ClientEventType = "status"
	ClientEventSeeked               ClientEventType = "seeked"
	ClientEventCompleted            ClientEventType = "completed"
	ClientEventEnded                ClientEventType = "ended"
	ClientEventPlayerError          ClientEventType = "player-error"
	ClientEventTerminated           ClientEventType = "terminated"
	ClientEventFullscreenChanged    ClientEventType = "fullscreen-changed"
	ClientEventPipChanged           ClientEventType = "pip-changed"
	ClientEventAudioTrackChanged    ClientEventType = "audio-track-changed"
	ClientEventSubtitleTrackChanged ClientEventType = "subtitle-track-changed"
	ClientEventPlaylistState        ClientEventType = "playlist-state"
	ClientEventSkipData             ClientEventType = "skip-data"
)

type ServerEvent string

const (
	ServerEventOpenAndAwait      ServerEvent = "open-and-await"
	ServerEventAbortOpen         ServerEvent = "abort-open"
	ServerEventWatch             ServerEvent = "watch"
	ServerEventStreamError       ServerEvent = "stream-error"
	ServerEventPause             ServerEvent = "pause"
	ServerEventResume            ServerEvent = "resume"
	ServerEventSeek              ServerEvent = "seek"
	ServerEventSeekTo            ServerEvent = "seek-to"
	ServerEventTerminate         ServerEvent = "terminate"
	ServerEventSetFullscreen     ServerEvent = "set-fullscreen"
	ServerEventSetPip            ServerEvent = "set-pip"
	ServerEventSetAudioTrack     ServerEvent = "set-audio-track"
	ServerEventSetSubtitleTrack  ServerEvent = "set-subtitle-track"
	ServerEventAddSubtitleTrack  ServerEvent = "add-subtitle-track"
	ServerEventShowMessage       ServerEvent = "show-message"
	ServerEventGetStatus         ServerEvent = "get-status"
	ServerEventGetPlaylist       ServerEvent = "get-playlist"
	ServerEventGetSkipData       ServerEvent = "get-skip-data"
	ServerEventSetSkipData       ServerEvent = "set-skip-data"
	ServerEventPlayPlaylistEntry ServerEvent = "play-playlist-episode"
	ServerEventInSightData       ServerEvent = "in-sight-data"
)

type InSightData struct {
	Characters  []*InSightCharacter `json:"characters,omitempty"`
	Suggestions []*InSightSegment   `json:"suggestions,omitempty"`
}

type InSightSegment struct {
	CharacterID int     `json:"characterId"`
	StartTime   float64 `json:"startTime"`
	EndTime     float64 `json:"endTime"`
}

type InSightCharacter struct {
	MalID  int    `json:"mal_id"`
	URL    string `json:"url"`
	Images struct {
		Jpg struct {
			ImageURL string `json:"image_url"`
		} `json:"jpg"`
		Webp struct {
			ImageURL      string `json:"image_url"`
			SmallImageURL string `json:"small_image_url"`
		} `json:"webp"`
	} `json:"images"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Favorites int    `json:"favorites"`
}

type InSightCharacterDetails struct {
	MalID  int    `json:"mal_id"`
	URL    string `json:"url"`
	Images struct {
		Jpg struct {
			ImageURL string `json:"image_url"`
		} `json:"jpg"`
		Webp struct {
			ImageURL      string `json:"image_url"`
			SmallImageURL string `json:"small_image_url"`
		} `json:"webp"`
	} `json:"images"`
	Name      string   `json:"name"`
	NameKanji string   `json:"name_kanji"`
	Nicknames []string `json:"nicknames"`
	Favorites int      `json:"favorites"`
	About     string   `json:"about"`
}
