package matching

import (
	"seanime/internal/catalog/anime"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"seanime/internal/releases/localfile"
)

// ScanMatchingStartedEvent is triggered when the matching process begins.
// Prevent default to skip the default matching, in which case modified local files will be used.
type ScanMatchingStartedEvent struct {
	hook_resolver.Event
	// Local files to be matched.
	// If default is prevented, these local files will be returned.
	LocalFiles []*localfile.LocalFile `json:"localFiles"`
	// Media to be matched against the local files.
	NormalizedMedia []*anime.NormalizedMedia `json:"normalizedMedia"`
	// Legacy matching algorithm.
	// Only used when the legacy matching system is enabled.
	Algorithm string `json:"algorithm"`
	// Legacy matching threshold.
	// Only used when the legacy matching system is enabled.
	Threshold float64 `json:"threshold"`
}

// ScanLocalFileMatchedEvent is triggered when a local file is matched with media and before the match is analyzed.
// Prevent default to skip the default analysis and override the match.
type ScanLocalFileMatchedEvent struct {
	hook_resolver.Event
	// Can be nil if there's no match
	Match     *anime.NormalizedMedia `json:"match"`
	Found     bool                   `json:"found"`
	LocalFile *localfile.LocalFile   `json:"localFile"`
	Score     float64                `json:"score"`
}

// ScanMatchingCompletedEvent is triggered when the matching process completes.
type ScanMatchingCompletedEvent struct {
	hook_resolver.Event
	LocalFiles []*localfile.LocalFile `json:"localFiles"`
}

// ScanHydrationStartedEvent is triggered when the file hydration process begins.
// Prevent default to skip the rest of the hydration process, in which case the event's local files will be used.
type ScanHydrationStartedEvent struct {
	hook_resolver.Event
	// Local files to be hydrated.
	LocalFiles []*localfile.LocalFile `json:"localFiles"`
	// Media to be hydrated.
	AllMedia []*anime.NormalizedMedia `json:"allMedia"`
}

// ScanLocalFileHydrationStartedEvent is triggered when a local file's metadata is about to be hydrated.
// Prevent default to skip the default hydration and override the hydration.
type ScanLocalFileHydrationStartedEvent struct {
	hook_resolver.Event
	LocalFile *localfile.LocalFile   `json:"localFile"`
	Media     *anime.NormalizedMedia `json:"media"`
}

// ScanLocalFileHydratedEvent is triggered when a local file's metadata is hydrated
type ScanLocalFileHydratedEvent struct {
	hook_resolver.Event
	LocalFile *localfile.LocalFile `json:"localFile"`
	MediaId   int                  `json:"mediaId"`
	Episode   int                  `json:"episode"`
}
