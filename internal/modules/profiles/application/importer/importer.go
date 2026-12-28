// Package importer exports and imports a whole profile as JSON (plan §3.5): the export file
// format, with the profile, its settings, theme and auto-select, and the library's part (the
// list, custom lists, favourites, watch history and activity), which it gets from the library
// module's lists contract. The AniList list imports are the library module's (refactor step
// S-17d).
package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/library/contracts/history"
	lists "seanime/internal/modules/library/contracts/lists"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/settings"
	"sort"
	"strings"
	"time"
)

const (
	// Format identifies the profile export JSON.
	Format = "garceslab-anime-profile"
	// Version is the export format version.
	Version = 1
)

//----------------------------------------------------------------------------------------------------------------------
// JSON export / import

type ProfileExportInfo struct {
	Name          string  `json:"name"`
	AvatarID      string  `json:"avatarId"`
	Color         *string `json:"color,omitempty"`
	ScoreFormat   string  `json:"scoreFormat"`
	TitleLanguage string  `json:"titleLanguage"`
}

// ProfileExport is the profile export JSON (plan §3.5).
type ProfileExport struct {
	Format          string                          `json:"format"`
	Version         int                             `json:"version"`
	ExportedAt      int64                           `json:"exportedAt"`
	Profile         ProfileExportInfo               `json:"profile"`
	Settings        *settings.ProfileSettings       `json:"settings"`
	Theme           json.RawMessage                 `json:"theme,omitempty"`
	Autoselect      json.RawMessage                 `json:"autoselect,omitempty"`
	Entries         []lists.ProfileImportEntry      `json:"entries"`
	CustomLists     []lists.ProfileExportCustomList `json:"customLists"`
	Favourites      []lists.ProfileExportFavourite  `json:"favourites"`
	WatchHistory    []history.WatchHistoryRow       `json:"watchHistory"`
	EpisodeProgress []history.EpisodeProgressRow    `json:"episodeProgress"`
	Activity        []lists.ProfileExportActivity   `json:"activity"`
}

// SettingsReader is what the export reads from the profile's settings (the module's settings
// store): the settings, and the theme and auto-select JSON exactly as stored.
type SettingsReader interface {
	Get(ctx context.Context, profileID int64) (*settings.ProfileSettings, error)
	RawTheme(ctx context.Context, profileID int64) json.RawMessage
	RawAutoSelect(ctx context.Context, profileID int64) json.RawMessage
}

// BuildExport collects everything a profile owns. Every query filters by profile_id.
func BuildExport(ctx context.Context, store SettingsReader, p lists.ProfileList, prof *profiles.Profile, now time.Time) (*ProfileExport, error) {
	if prof == nil || p == nil || p.ProfileID() != prof.ID {
		return nil, errors.New("importer: profile mismatch")
	}
	pid := prof.ID
	out := &ProfileExport{
		Format: Format, Version: Version, ExportedAt: now.Unix(),
		Profile: ProfileExportInfo{Name: prof.Name, AvatarID: prof.AvatarID, Color: prof.Color, ScoreFormat: prof.ScoreFormat, TitleLanguage: prof.TitleLanguage},
	}

	st, err := store.Get(ctx, pid)
	if err != nil {
		return nil, err
	}
	out.Settings = st.ForClients()
	out.Theme = store.RawTheme(ctx, pid)
	out.Autoselect = store.RawAutoSelect(ctx, pid)

	lib, err := p.ExportLibrary(ctx)
	if err != nil {
		return nil, err
	}
	out.Entries, out.CustomLists, out.Favourites = lib.Entries, lib.CustomLists, lib.Favourites
	out.WatchHistory, out.EpisodeProgress, out.Activity = lib.WatchHistory, lib.EpisodeProgress, lib.Activity
	return out, nil
}

// ParseJSON reads a profile export, or an AniList-shaped AnimeCollection (e.g. a simulated
// platform collection): it returns the export (with the custom list membership merged into its
// entries) or the collection.
func ParseJSON(data []byte) (col *anilist.AnimeCollection, exp *ProfileExport, err error) {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", lists.ErrInvalidFile, err)
	}
	if _, ok := probe["MediaListCollection"]; ok {
		var c anilist.AnimeCollection
		if err := json.Unmarshal(data, &c); err != nil {
			return nil, nil, fmt.Errorf("%w: %v", lists.ErrInvalidFile, err)
		}
		return &c, nil, nil
	}
	var e ProfileExport
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", lists.ErrInvalidFile, err)
	}
	if e.Format != Format {
		return nil, nil, fmt.Errorf("%w: unknown format", lists.ErrInvalidFile)
	}
	if e.Version > Version {
		return nil, nil, fmt.Errorf("%w: export version %d is newer than this server (%d)", lists.ErrInvalidFile, e.Version, Version)
	}
	// Custom list membership may come from either side of the export.
	byMedia := map[int]int{}
	for i, en := range e.Entries {
		byMedia[en.MediaID] = i
	}
	for _, l := range e.CustomLists {
		for _, mid := range l.MediaIDs {
			if i, ok := byMedia[mid]; ok && !contains(e.Entries[i].CustomLists, l.Name) {
				e.Entries[i].CustomLists = append(e.Entries[i].CustomLists, l.Name)
			}
		}
	}
	return nil, &e, nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

// ImportJSON imports a JSON file into the profile: list entries (and custom
// lists), plus watch history and episode progress when the file is an export.
func ImportJSON(ctx context.Context, p lists.ProfileList, data []byte, mode lists.ImportMode) (*lists.ProfileImportResult, error) {
	col, exp, err := ParseJSON(data)
	if err != nil {
		return nil, err
	}
	if col != nil {
		// An AniList-shaped collection: its entries, nothing else.
		return p.ImportCollection(ctx, col, mode, "json")
	}
	entries := exp.Entries
	if len(entries) > lists.MaxImportEntries {
		return nil, fmt.Errorf("%w: too many entries", lists.ErrInvalidFile)
	}
	if len(entries) == 0 && len(exp.WatchHistory) == 0 && len(exp.Favourites) == 0 {
		return nil, lists.ErrNothingToImport
	}
	res := &lists.ProfileImportResult{}
	if len(entries) > 0 {
		res, err = p.Import(ctx, entries, mode, "json")
		if err != nil {
			return nil, err
		}
	}
	if err := p.ImportHistory(ctx, exp.WatchHistory, exp.EpisodeProgress, mode); err != nil {
		return nil, err
	}
	if len(exp.Favourites) > 0 {
		favs := make([]lists.ProfileFavourite, 0, len(exp.Favourites))
		for _, f := range exp.Favourites {
			favs = append(favs, lists.ProfileFavourite{Kind: f.Kind, RefID: f.RefID, Position: f.Position})
		}
		// Keep the exported order: sort by kind then position.
		sort.SliceStable(favs, func(i, j int) bool {
			if favs[i].Kind != favs[j].Kind {
				return favs[i].Kind < favs[j].Kind
			}
			return favs[i].Position < favs[j].Position
		})
		n, err := p.ImportFavourites(ctx, favs, mode)
		if err != nil {
			return nil, err
		}
		res.Favourites = n
	}
	return res, nil
}
