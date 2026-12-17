package releases

import (
	"seanime/internal/modules/catalog/contracts/anilist"

	"github.com/rs/zerolog"
)

// TorrentAnalyzer finds which file of a release is which episode (the torrent analysis).
type TorrentAnalyzer interface {
	AnalyzeTorrentFiles(opts AnalyzeOptions) (TorrentAnalysis, error)
}

// AnalyzeOptions are the files of a release and the anime they should belong to.
type AnalyzeOptions struct {
	Logger    *zerolog.Logger
	Filepaths []string               // Filepath of the torrent files
	Media     *anilist.CompleteAnime // The media to compare the files with
	// ForceMatch skips the matching and gives every file the media (the media is already
	// known, as in auto-select).
	ForceMatch bool
}

// TorrentAnalysis is the result of an analysis.
type TorrentAnalysis interface {
	// GetFileByAniDBEpisode returns the file of an AniDB episode ("1", "S1"...).
	GetFileByAniDBEpisode(episode string) (AnalyzedFile, bool)
}

// AnalyzedFile is one analyzed file of a release.
type AnalyzedFile interface {
	GetIndex() int   // its index in the release's file list
	GetPath() string // its path in the release
	GetName() string // its file name
}
