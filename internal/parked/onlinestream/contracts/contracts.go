// Package contracts is what a future online streaming feature must offer (the feature is parked,
// see ../README.md): the OnlineStreaming interface, the types its routes returned and the plugin
// hook event it fired, with the same names and JSON, so the generated TypeScript types
// (Onlinestream_*) and the plugin type definitions don't change.
package contracts

import (
	"context"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	hibikeonlinestream "seanime/internal/modules/extensions/contracts/hibike/onlinestream"
)

// OnlineStreaming finds an anime on a streaming website through an online streaming provider
// extension, lists its episodes and returns the video sources of one episode.
type OnlineStreaming interface {
	EpisodeList(ctx context.Context, mediaID int, provider string, dubbed bool) (*EpisodeListResponse, error)
	EpisodeSource(ctx context.Context, mediaID int, provider string, episodeNumber int, dubbed bool) (*EpisodeSource, error)
	Mapping(ctx context.Context, provider string, mediaID int) (MappingResponse, error)
}

type (
	Episode struct {
		Number      int            `json:"number"`
		Title       string         `json:"title,omitempty"`
		Image       string         `json:"image,omitempty"`
		Description string         `json:"description,omitempty"`
		IsFiller    bool           `json:"isFiller,omitempty"`
		Metadata    *anime.Episode `json:"metadata"`
	}

	EpisodeSource struct {
		Number       int            `json:"number"`
		VideoSources []*VideoSource `json:"videoSources"`
	}

	VideoSource struct {
		Server    string                             `json:"server"`
		Headers   map[string]string                  `json:"headers,omitempty"`
		URL       string                             `json:"url"`
		Label     string                             `json:"label,omitempty"`
		Quality   string                             `json:"quality"`
		Type      hibikeonlinestream.VideoSourceType `json:"type"`
		Subtitles []*Subtitle                        `json:"subtitles,omitempty"`
	}

	EpisodeListResponse struct {
		Episodes []*Episode         `json:"episodes"`
		Media    *anilist.BaseAnime `json:"media"`
	}

	Subtitle struct {
		URL       string `json:"url"`
		Language  string `json:"language"`
		IsDefault bool   `json:"isDefault"`
	}
)

type MappingResponse struct {
	AnimeId *string `json:"animeId"`
}
