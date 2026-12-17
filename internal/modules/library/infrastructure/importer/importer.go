// Package importer imports profile lists (plan §3.5): a public AniList list by user name
// (anonymous, anime only), a private one with a token, the AniList favourites, and the watch
// history of a profile export.
package importer

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/library/contracts/history"
	"seanime/internal/modules/library/infrastructure/localplatform"
	"strings"

	"gorm.io/gorm"
)

// MaxImportEntries caps an import.
const MaxImportEntries = 20000

var (
	ErrInvalidUsername = errors.New("PROFILE_IMPORT_INVALID_USERNAME")
	ErrListUnavailable = errors.New("PROFILE_IMPORT_LIST_UNAVAILABLE") // private or unknown user
	ErrInvalidFile     = errors.New("PROFILE_IMPORT_INVALID_FILE")
	ErrNothingToImport = errors.New("PROFILE_IMPORT_NOTHING_TO_IMPORT")
)

// AniList user names: 2-20 letters and digits.
var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{2,20}$`)

// AnimeCollectionFetcher is the anonymous AniList query used for public lists.
type AnimeCollectionFetcher interface {
	AnimeCollection(ctx context.Context, userName *string) (*anilist.AnimeCollection, error)
}

// ClientFetcher adapts an anilist.AnilistClient. It refuses authenticated clients.
type ClientFetcher struct{ Client anilist.AnilistClient }

func (f ClientFetcher) AnimeCollection(ctx context.Context, userName *string) (*anilist.AnimeCollection, error) {
	if f.Client == nil {
		return nil, errors.New("importer: no AniList client")
	}
	if f.Client.IsAuthenticated() {
		return nil, errors.New("importer: public list imports must use an anonymous AniList client")
	}
	// The wrapper refuses collection queries without a token; public lists don't need one.
	if impl, ok := f.Client.(*anilistapi.AnilistClientImpl); ok && impl.Client != nil {
		return impl.Client.AnimeCollection(ctx, userName)
	}
	return f.Client.AnimeCollection(ctx, userName)
}

// ImportPublicAnilist imports the public anime list of an AniList user.
func ImportPublicAnilist(ctx context.Context, p *localplatform.Platform, fetcher AnimeCollectionFetcher, username string, mode localplatform.ImportMode) (*localplatform.ProfileImportResult, error) {
	username = strings.TrimSpace(username)
	if !usernameRe.MatchString(username) {
		return nil, ErrInvalidUsername
	}
	col, err := fetcher.AnimeCollection(ctx, &username)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrListUnavailable, err)
	}
	return ImportCollection(ctx, p, col, mode, "anilist:"+username)
}

// ImportCollection imports an AniList-shaped anime collection.
func ImportCollection(ctx context.Context, p *localplatform.Platform, col *anilist.AnimeCollection, mode localplatform.ImportMode, source string) (*localplatform.ProfileImportResult, error) {
	entries := localplatform.FromAnilistCollection(col)
	if len(entries) == 0 {
		return nil, ErrNothingToImport
	}
	if len(entries) > MaxImportEntries {
		return nil, fmt.Errorf("%w: too many entries", ErrInvalidFile)
	}
	return p.Import(ctx, entries, mode, source)
}

// ImportContinuity imports the watch history and episode progress of a profile export.
func ImportContinuity(ctx context.Context, db *gorm.DB, pid int64, watchHistory []history.WatchHistoryRow, episodeProgress []history.EpisodeProgressRow, mode localplatform.ImportMode) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if mode == localplatform.ImportReplace {
			if err := tx.Exec("DELETE FROM watch_history WHERE profile_id = ?", pid).Error; err != nil {
				return err
			}
			if err := tx.Exec("DELETE FROM episode_progress WHERE profile_id = ?", pid).Error; err != nil {
				return err
			}
		}
		for _, r := range watchHistory {
			if r.MediaID <= 0 {
				continue
			}
			if err := tx.Exec(`INSERT INTO watch_history (profile_id, media_id, episode_number, kind, filepath, position_sec, duration, time_added, time_updated)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(profile_id, media_id) DO UPDATE SET episode_number = excluded.episode_number, kind = excluded.kind, filepath = excluded.filepath,
  position_sec = excluded.position_sec, duration = excluded.duration, time_updated = excluded.time_updated
WHERE excluded.time_updated > watch_history.time_updated`,
				pid, r.MediaID, r.EpisodeNumber, r.Kind, r.Filepath, r.PositionSec, r.Duration, r.TimeAdded, r.TimeUpdated).Error; err != nil {
				return err
			}
		}
		for _, r := range episodeProgress {
			if r.MediaID <= 0 {
				continue
			}
			if err := tx.Exec(`INSERT INTO episode_progress (profile_id, media_id, episode_number, position_sec, duration, completed, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(profile_id, media_id, episode_number) DO UPDATE SET position_sec = excluded.position_sec, duration = excluded.duration,
  completed = excluded.completed, updated_at = excluded.updated_at
WHERE excluded.updated_at > episode_progress.updated_at`,
				pid, r.MediaID, r.EpisodeNumber, r.PositionSec, r.Duration, r.Completed, r.UpdatedAt).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
