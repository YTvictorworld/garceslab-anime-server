// Package contracts is what a future Discord rich presence must offer (the feature is parked,
// see ../README.md): the Presence interface, the activities the API, the playback code and
// plugins send, and the plugin hook events. The types keep their old names and JSON, so the
// generated TypeScript types and the plugin type definitions (DiscordRPC_*) don't change.
package contracts

import "seanime/internal/database/models"

// Presence shows what the user watches or reads as their Discord status, through the Discord
// desktop app on the same machine as the server.
type Presence interface {
	// SetAnimeActivity shows an episode with its progress (the player sends it when playback
	// starts).
	SetAnimeActivity(a *AnimeActivity) error
	// UpdateAnimeActivity updates the progress of the current episode, or pauses it.
	UpdateAnimeActivity(progress int, duration int, paused bool) error
	// LegacySetAnimeActivity shows an episode without progress.
	LegacySetAnimeActivity(a *LegacyAnimeActivity) error
	// SetMangaActivity shows a manga chapter.
	SetMangaActivity(a *MangaActivity) error
	// SetCustomActivity shows an activity a plugin built.
	SetCustomActivity(a *CustomActivity) error
	// Close clears the status and disconnects from Discord.
	Close() error
	// SetSettings applies the Discord section of the app settings (saved settings keep it).
	SetSettings(settings *models.DiscordSettings) error
	// SetUsername sets the AniList user name the status links to.
	SetUsername(username string) error
}

type AnimeActivity struct {
	ID                  int     `json:"id"`
	Title               string  `json:"title"`
	Image               string  `json:"image"`
	IsMovie             bool    `json:"isMovie"`
	EpisodeNumber       int     `json:"episodeNumber"`
	Paused              bool    `json:"paused"`
	Progress            int     `json:"progress"`
	Duration            int     `json:"duration"`
	TotalEpisodes       *int    `json:"totalEpisodes,omitempty"`
	CurrentEpisodeCount *int    `json:"currentEpisodeCount,omitempty"`
	EpisodeTitle        *string `json:"episodeTitle,omitempty"`
}

type LegacyAnimeActivity struct {
	ID            int    `json:"id"`
	Title         string `json:"title"`
	Image         string `json:"image"`
	IsMovie       bool   `json:"isMovie"`
	EpisodeNumber int    `json:"episodeNumber"`
}

type MangaActivity struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Image   string `json:"image"`
	Chapter string `json:"chapter"`
}

type CustomActivity struct {
	Type           *int      `json:"type,omitempty"`
	Details        string    `json:"details"`
	State          string    `json:"state,omitempty"`
	LargeImageKey  string    `json:"largeImageKey,omitempty"`
	LargeImageText string    `json:"largeImageText,omitempty"`
	SmallImageKey  string    `json:"smallImageKey,omitempty"`
	SmallImageText string    `json:"smallImageText,omitempty"`
	Buttons        []*Button `json:"buttons,omitempty"`
	StartTimestamp *int64    `json:"startTimestamp,omitempty"`
	EndTimestamp   *int64    `json:"endTimestamp,omitempty"`
}

type Button struct {
	Label string `json:"label,omitempty"`
	Url   string `json:"url,omitempty"`
}
