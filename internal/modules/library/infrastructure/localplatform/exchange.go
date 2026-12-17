package localplatform

// The library's part of a profile export and the activity log (refactor step S-17d: these reads
// were in internal/profiles/importer and internal/handlers; they read the library's tables, so
// they moved here with the queries unchanged).

import (
	"context"
	"seanime/internal/modules/library/contracts/history"
	lists "seanime/internal/modules/library/contracts/lists"
)

// Activity returns the latest rows of the profile's activity log, newest first.
func (p *Platform) Activity(ctx context.Context, limit int) ([]*lists.ProfileActivity, error) {
	ret := make([]*lists.ProfileActivity, 0)
	if err := p.db.WithContext(ctx).Table("activity_log").
		Select("id, media_type, media_id, kind, episode, old_value, new_value, created_at").
		Where("profile_id = ?", p.profileID).Order("created_at DESC, id DESC").Limit(limit).Scan(&ret).Error; err != nil {
		return nil, err
	}
	return ret, nil
}

// ExportLibrary collects the profile's list, custom lists, favourites, watch history and
// activity for a profile export. Every query filters by profile_id.
func (p *Platform) ExportLibrary(ctx context.Context) (*lists.LibraryExport, error) {
	pid := p.profileID
	out := &lists.LibraryExport{
		Entries: []ProfileImportEntry{}, CustomLists: []lists.ProfileExportCustomList{}, Favourites: []lists.ProfileExportFavourite{},
		WatchHistory: []history.WatchHistoryRow{}, EpisodeProgress: []history.EpisodeProgressRow{}, Activity: []lists.ProfileExportActivity{},
	}

	customLists, err := p.CustomLists(ctx)
	if err != nil {
		return nil, err
	}
	membership := map[int][]string{}
	for _, l := range customLists {
		out.CustomLists = append(out.CustomLists, lists.ProfileExportCustomList{Name: l.Name, MediaIDs: l.MediaIDs})
		for _, mid := range l.MediaIDs {
			membership[mid] = append(membership[mid], l.Name)
		}
	}

	rows, err := p.Entries(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out.Entries = append(out.Entries, ProfileImportEntry{
			MediaID: r.MediaID, Status: r.Status, Progress: r.Progress, ScoreRaw: r.ScoreRaw, Repeat: r.Repeat,
			Private: r.Private, HiddenFromStatusLists: r.HiddenFromStatusLists, Notes: r.Notes,
			StartedAt: r.StartedAt(), CompletedAt: r.CompletedAt(), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			CustomLists: membership[r.MediaID],
		})
	}

	db := p.db
	if err := db.WithContext(ctx).Table("favourites").Select("kind, ref_id, position").Where("profile_id = ?", pid).
		Order("kind, position").Scan(&out.Favourites).Error; err != nil {
		return nil, err
	}
	if err := db.WithContext(ctx).Table("watch_history").Where("profile_id = ?", pid).Order("time_updated DESC").Find(&out.WatchHistory).Error; err != nil {
		return nil, err
	}
	if err := db.WithContext(ctx).Table("episode_progress").Where("profile_id = ?", pid).Order("media_id, episode_number").Find(&out.EpisodeProgress).Error; err != nil {
		return nil, err
	}
	if err := db.WithContext(ctx).Table("activity_log").Select("media_type, media_id, kind, episode, old_value, new_value, created_at").
		Where("profile_id = ?", pid).Order("created_at, id").Scan(&out.Activity).Error; err != nil {
		return nil, err
	}
	return out, nil
}
