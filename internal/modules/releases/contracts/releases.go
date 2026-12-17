package releases

// Releases builds the releases module's services for legacy code (core, the debrid client,
// torrent streaming). internal/host passes the implementation to core.NewApp.
type Releases interface {
	// NewAutoSelect builds an auto-select for one user (each user has its own status callbacks).
	NewAutoSelect(opts AutoSelectOptions) AutoSelect
	// TorrentAnalyzer finds an episode's file in a release.
	TorrentAnalyzer() TorrentAnalyzer
	// NewTrackProbeCache opens the track probe's cache in dir ("" = a no-op cache).
	NewTrackProbeCache(dir string) TrackProbeCache
	// NewTrackPreference builds a preference from the TV player's comma-separated settings
	// ("spa, es, spanish").
	NewTrackPreference(subtitles, audio, ignoredLabels string) TrackPreference
	// ParseLanguages parses a comma-separated language list into canonical keys ("es", "en"),
	// deduplicated, in order.
	ParseLanguages(list string) []string
}
