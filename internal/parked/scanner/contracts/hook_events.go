package contracts

// The hook events of the local library scan (refactor step S-16b). The scanner is parked: these
// hooks are still defined in the hook manager (extensions/contracts/hook), so plugins that register them keep loading, but they
// never fire. The matching and hydration events (ScanMatchingStartedEvent, ...) stay with the
// matching in the releases module, which still fires them when it analyses a release's files.

import (
	"seanime/internal/catalog/anime"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"seanime/internal/releases/localfile"
)

// ScanStartedEvent is triggered when the scanning process begins.
// Prevent default to skip the rest of the scanning process and return the local files.
type ScanStartedEvent struct {
	hook_resolver.Event
	// The main directory to scan
	LibraryPath string `json:"libraryPath"`
	// Other directories to scan
	OtherLibraryPaths []string `json:"otherLibraryPaths"`
	// Whether to use enhanced scanning,
	// Enhanced scanning will fetch media from AniList based on the local files' titles,
	// and use the metadata to match the local files.
	Enhanced bool `json:"enhanced"`
	// Whether to skip locked files
	SkipLocked bool `json:"skipLocked"`
	// Whether to skip ignored files
	SkipIgnored bool `json:"skipIgnored"`
	// All previously scanned local files
	LocalFiles []*localfile.LocalFile `json:"localFiles"`
}

// ScanFilePathsRetrievedEvent is triggered when the file paths to scan are retrieved.
// The event includes file paths from all directories to scan.
// The event includes file paths of local files that will be skipped.
type ScanFilePathsRetrievedEvent struct {
	hook_resolver.Event
	FilePaths []string `json:"filePaths"`
}

// ScanLocalFilesParsedEvent is triggered right after the file paths are parsed into local file objects.
// The event does not include local files that are skipped.
type ScanLocalFilesParsedEvent struct {
	hook_resolver.Event
	LocalFiles []*localfile.LocalFile `json:"localFiles"`
}

// ScanCompletedEvent is triggered when the scanning process finishes.
// The event includes all the local files (skipped and scanned) to be inserted as a new entry.
// Right after this event, the local files will be inserted as a new entry.
type ScanCompletedEvent struct {
	hook_resolver.Event
	LocalFiles []*localfile.LocalFile `json:"localFiles"`
	Duration   int                    `json:"duration"` // in milliseconds
}

// ScanMediaFetcherStartedEvent is triggered right before Seanime starts fetching media to be matched against the local files.
type ScanMediaFetcherStartedEvent struct {
	hook_resolver.Event
	// Whether to use enhanced scanning.
	// Enhanced scanning will fetch media from AniList based on the local files' titles,
	// and use the metadata to match the local files.
	Enhanced bool `json:"enhanced"`
	// Whether enhanced scanning will use Anime Offline Database as matching data.
	// If false, enhanced scanning will use titles parsed from the local files.
	EnhanceWithOfflineDatabase bool `json:"enhanceWithOfflineDatabase"`
	// If true, the anime collection will not be used as matching data.
	DisableAnimeCollection bool `json:"disableAnimeCollection"`
}

// ScanMediaFetcherCompletedEvent is triggered when the media fetcher completes.
// The event includes all the media fetched from AniList.
// The event includes the media IDs that are not in the user's collection.
type ScanMediaFetcherCompletedEvent struct {
	hook_resolver.Event
	// All media fetched from AniList, to be matched against the local files.
	AllMedia []*anime.NormalizedMedia `json:"allMedia"`
	// Media IDs that are not in the user's collection.
	UnknownMediaIds []int `json:"unknownMediaIds"`
}
