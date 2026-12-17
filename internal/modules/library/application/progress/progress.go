// Package progress is the use case behind the library's Progress contract.
package progress

import (
	"context"
	"seanime/internal/modules/catalog/contracts/platform"
	library "seanime/internal/modules/library/contracts"
)

// Progress writes the progress through the platform in use: the profile's own list (profiles
// router), or AniList without profiles.
type Progress struct {
	platform func() platform.Platform
}

var _ library.Progress = (*Progress)(nil)

// New builds the use case. platform is called on every write, because the platform in use
// changes (AniList login, profiles).
func New(platform func() platform.Platform) *Progress {
	return &Progress{platform: platform}
}

// UpdateEpisodeProgress is the platform's UpdateEntryProgress, unchanged.
func (p *Progress) UpdateEpisodeProgress(ctx context.Context, mediaID int, progress int, totalEpisodes *int) error {
	return p.platform().UpdateEntryProgress(ctx, mediaID, progress, totalEpisodes)
}
