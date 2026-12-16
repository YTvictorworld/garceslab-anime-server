// Package contracts is what a future manga reader must offer (the feature is parked, see
// ../README.md): the Reader interface and the types its routes returned (chapters, pages, source
// preferences, source refresh, downloads), with the same names and JSON, so the generated
// TypeScript types (Manga_*) don't change. The manga list and entry pages (AniList data) are not
// parked: they stay in internal/manga.
package contracts

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	hibikemanga "seanime/internal/modules/extensions/contracts/hibike/manga"
)

// Reader finds a manga on a source (a manga provider extension), lists its chapters, returns the
// pages of a chapter and downloads chapters to the server.
type Reader interface {
	Chapters(ctx context.Context, mediaID int, provider string) (*ChapterContainer, error)
	Pages(ctx context.Context, mediaID int, provider string, chapterID string) (*PageContainer, error)
	Download(ctx context.Context, chapters []DownloadChapter) error
}

// DownloadChapter is one chapter to download.
type DownloadChapter struct {
	Provider  string
	MediaID   int
	ChapterID string
}

// ChapterContainer is used to display the list of chapters from a provider in the client.
// It is cached in a unique file cache bucket with a key of the format: {provider}${mediaId}
type ChapterContainer struct {
	MediaId  int                           `json:"mediaId"`
	Provider string                        `json:"provider"`
	Chapters []*hibikemanga.ChapterDetails `json:"chapters"`
}

type MangaLatestChapterNumberItem struct {
	Provider  string `json:"provider"`
	Scanlator string `json:"scanlator"`
	Language  string `json:"language"`
	Number    int    `json:"number"`
}

type MappingPreview struct {
	ChapterCount int      `json:"chapterCount"`
	Latest       string   `json:"latest"`
	Languages    []string `json:"languages"`
	Scanlators   []string `json:"scanlators"`
}

type MappingResponse struct {
	MangaID *string `json:"mangaId"`
}

// PageContainer is used to display the list of pages from a chapter in the client.
// It is cached in the file cache bucket with a key of the format: {provider}${mediaId}${chapterId}
type PageContainer struct {
	MediaId        int                        `json:"mediaId"`
	Provider       string                     `json:"provider"`
	ChapterId      string                     `json:"chapterId"`
	Pages          []*hibikemanga.ChapterPage `json:"pages"`
	PageDimensions map[int]*PageDimension     `json:"pageDimensions"` // Indexed by page number
	IsDownloaded   bool                       `json:"isDownloaded"`   // TODO remove
}

// PageDimension is used to store the dimensions of a page.
// It is used by the client for 'Double Page' mode.
type PageDimension struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// MediaMap is created after reading the download directory.
// It is used to store all downloaded chapters for each media.
// The key is the media ID and the value is a map of provider to a list of chapters.
//
//	e.g., downloadDir/comick_1234_abc_13/
//	      downloadDir/comick_1234_def_13.5/
//
// -> { 1234: { "comick": [ { "chapterId": "abc", "chapterNumber": "13" }, { "chapterId": "def", "chapterNumber": "13.5" } ] } }
type MediaMap map[int]ProviderDownloadMap

// ProviderDownloadMap is used to store all downloaded chapters for a specific media and provider.
// The key is the provider and the value is a list of chapters.
type ProviderDownloadMap map[string][]ProviderDownloadMapChapterInfo

type ProviderDownloadMapChapterInfo struct {
	ChapterID     string `json:"chapterId"`
	ChapterNumber string `json:"chapterNumber"`
}

type MediaDownloadData struct {
	Downloaded ProviderDownloadMap `json:"downloaded"`
	Queued     ProviderDownloadMap `json:"queued"`
}

type DownloadListItem struct {
	MediaId int `json:"mediaId"`
	// Media will be nil if the manga is no longer in the user's collection.
	// The client should handle this case by displaying the download data without the media data.
	Media        *anilist.BaseManga  `json:"media"`
	DownloadData ProviderDownloadMap `json:"downloadData"`
}

type MangaProviderFilter struct {
	Scanlators []string `json:"scanlators"`
	Language   string   `json:"language"`
}

type MangaEntryPreference struct {
	Provider string                         `json:"provider"`
	Filters  map[string]MangaProviderFilter `json:"filters"`
}

type MangaPreferences struct {
	Entries map[int]MangaEntryPreference `json:"entries"`
}

type MangaProviderFilterPatch struct {
	Provider   string    `json:"provider"`
	Scanlators *[]string `json:"scanlators,omitempty"`
	Language   *string   `json:"language,omitempty"`
}

type MangaPreferencePatch struct {
	Provider *string                   `json:"provider,omitempty"`
	Filter   *MangaProviderFilterPatch `json:"filter,omitempty"`
}

type MangaPreferencesUpdatedPayload struct {
	MediaIds []int `json:"mediaIds"`
}

type MangaSourceRefreshMode string

const (
	MangaSourceRefreshSelected        MangaSourceRefreshMode = "refresh_selected"
	MangaSourceRefreshMissing         MangaSourceRefreshMode = "find_missing"
	MangaSourceRefreshSelectedMissing MangaSourceRefreshMode = "refresh_and_find"
	MangaSourceRefreshAll             MangaSourceRefreshMode = "reevaluate_all"
)

type MangaSourceRefreshStatus string

const (
	MangaSourceRefreshRunning   MangaSourceRefreshStatus = "running"
	MangaSourceRefreshStopping  MangaSourceRefreshStatus = "stopping"
	MangaSourceRefreshCompleted MangaSourceRefreshStatus = "completed"
	MangaSourceRefreshCancelled MangaSourceRefreshStatus = "cancelled"
	MangaSourceRefreshFailed    MangaSourceRefreshStatus = "failed"
)

type MangaSourceRefreshStage string

const (
	MangaSourceRefreshRefreshing  MangaSourceRefreshStage = "refreshing"
	MangaSourceRefreshDiscovering MangaSourceRefreshStage = "discovering"
	MangaSourceRefreshDone        MangaSourceRefreshStage = "done"
)

type MangaSourceRefreshIssue struct {
	MediaId   int      `json:"mediaId"`
	Title     string   `json:"title"`
	Kind      string   `json:"kind"`
	Providers []string `json:"providers"`
}

type MangaSourceRefreshChange struct {
	MediaId      int    `json:"mediaId"`
	Title        string `json:"title"`
	FromProvider string `json:"fromProvider"`
	ToProvider   string `json:"toProvider"`
	Kind         string `json:"kind"`
}

type MangaSourceRefreshResult struct {
	Refreshed int                        `json:"refreshed"`
	Found     int                        `json:"found"`
	Replaced  int                        `json:"replaced"`
	NotFound  int                        `json:"notFound"`
	Failed    int                        `json:"failed"`
	Changes   []MangaSourceRefreshChange `json:"changes"`
	Issues    []MangaSourceRefreshIssue  `json:"issues"`
}

type MangaSourceRefreshJob struct {
	Id      string                   `json:"id"`
	Mode    MangaSourceRefreshMode   `json:"mode"`
	Status  MangaSourceRefreshStatus `json:"status"`
	Stage   MangaSourceRefreshStage  `json:"stage"`
	Current int                      `json:"current"`
	Total   int                      `json:"total"`
	Result  MangaSourceRefreshResult `json:"result"`
	Error   string                   `json:"error,omitempty"`
}
