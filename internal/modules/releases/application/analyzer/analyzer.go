package torrent_analyzer

import (
	"errors"
	"path/filepath"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/modules/releases/application/matching"
	"seanime/internal/releases/localfile"
	"seanime/internal/util"
	"seanime/internal/util/limiter"

	"github.com/rs/zerolog"
	lop "github.com/samber/lo/parallel"
)

type (
	// Analyzer is a service similar to the scanner, but it is used to analyze torrent files.
	// i.e. torrent files instead of local files.
	Analyzer struct {
		files               []*File
		media               *anilist.CompleteAnime
		platformRef         *util.Ref[platform.Platform]
		logger              *zerolog.Logger
		metadataProviderRef *util.Ref[metadata_provider.Provider]
		forceMatch          bool
		// hooks is the server's hook manager (S-18b (d)): the matcher's and hydrator's hooks run
		// on it.
		hooks hook.Manager
	}

	// Analysis contains the results of the analysis.
	Analysis struct {
		files         []*File // Hydrated after scanFiles is called
		selectedFiles []*File // Hydrated after findCorrespondingFiles is called
		media         *anilist.CompleteAnime
	}

	// File represents a torrent file and contains its metadata.
	File struct {
		index     int
		path      string
		localFile *localfile.LocalFile
	}
)

type (
	NewAnalyzerOptions struct {
		Logger              *zerolog.Logger
		Filepaths           []string               // Filepath of the torrent files
		Media               *anilist.CompleteAnime // The media to compare the files with
		PlatformRef         *util.Ref[platform.Platform]
		MetadataProviderRef *util.Ref[metadata_provider.Provider]
		// This basically skips the matching process and forces the media ID to be set.
		// Used for the auto-select feature because the media is already known.
		ForceMatch bool
		// HookManager is the server's hook manager (S-18b (d); nil: no plugin hears them, tests only).
		HookManager hook.Manager
	}
)

func NewAnalyzer(opts *NewAnalyzerOptions) *Analyzer {
	files := NewVideoFiles(opts.Filepaths)
	return &Analyzer{
		files:               files,
		media:               opts.Media,
		platformRef:         opts.PlatformRef,
		logger:              opts.Logger,
		metadataProviderRef: opts.MetadataProviderRef,
		forceMatch:          opts.ForceMatch,
		hooks:               opts.HookManager,
	}
}

// AnalyzeTorrentFiles scans the files and returns an Analysis struct containing methods to get the results.
func (a *Analyzer) AnalyzeTorrentFiles() (*Analysis, error) {
	if a.platformRef.IsAbsent() {
		return nil, errors.New("anilist client wrapper is nil")
	}

	if err := a.scanFiles(); err != nil {
		return nil, err
	}

	analysis := &Analysis{
		files: a.files,
		media: a.media,
	}

	return analysis, nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (a *Analysis) GetCorrespondingFiles() map[int]*File {
	ret, _ := a.getCorrespondingFiles(func(f *File) bool {
		return true
	})
	return ret
}

func (a *Analysis) GetCorrespondingMainFiles() map[int]*File {
	ret, _ := a.getCorrespondingFiles(func(f *File) bool {
		return f.localFile.IsMain()
	})
	return ret
}

func (a *Analysis) GetMainFileByEpisode(episodeNumber int) (*File, bool) {
	ret, _ := a.getCorrespondingFiles(func(f *File) bool {
		return f.localFile.IsMain()
	})
	for _, f := range ret {
		if f.localFile.Metadata.Episode == episodeNumber {
			return f, true
		}
	}
	return nil, false
}

func (a *Analysis) GetFileByAniDBEpisode(episode string) (*File, bool) {
	for _, f := range a.files {
		if f.localFile.Metadata.AniDBEpisode == episode {
			return f, true
		}
	}
	return nil, false
}

func (a *Analysis) GetUnselectedFiles() map[int]*File {
	_, uRet := a.getCorrespondingFiles(func(f *File) bool {
		return true
	})
	return uRet
}

func (a *Analysis) getCorrespondingFiles(filter func(f *File) bool) (map[int]*File, map[int]*File) {
	ret := make(map[int]*File)
	uRet := make(map[int]*File)
	for _, af := range a.files {
		if af.localFile.MediaId == a.media.ID {
			if filter(af) {
				ret[af.index] = af
			} else {
				uRet[af.index] = af
			}
		} else {
			uRet[af.index] = af
		}
	}
	return ret, uRet
}

// GetIndices returns the indices of the files.
//
// Example:
//
//	selectedFilesMap := analysis.GetCorrespondingMainFiles()
//	selectedIndices := analysis.GetIndices(selectedFilesMap)
func (a *Analysis) GetIndices(files map[int]*File) []int {
	indices := make([]int, 0)
	for i := range files {
		indices = append(indices, i)
	}
	return indices
}

func (a *Analysis) GetFiles() []*File {
	return a.files
}

// GetUnselectedIndices takes a map of selected files and returns the indices of the unselected files.
//
// Example:
//
//	analysis, _ := analyzer.AnalyzeTorrentFiles()
//	selectedFiles := analysis.GetCorrespondingMainFiles()
//	indicesToRemove := analysis.GetUnselectedIndices(selectedFiles)
func (a *Analysis) GetUnselectedIndices(files map[int]*File) []int {
	indices := make([]int, 0)
	for i := range a.files {
		if _, ok := files[i]; !ok {
			indices = append(indices, i)
		}
	}
	return indices
}

func (f *File) GetLocalFile() *localfile.LocalFile {
	return f.localFile
}

func (f *File) GetIndex() int {
	return f.index
}

func (f *File) GetPath() string {
	return f.path
}

// GetName is the file name (releases contract: AnalyzedFile).
func (f *File) GetName() string {
	return f.localFile.Name
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// scanFiles scans the files and matches them with the media.
func (a *Analyzer) scanFiles() error {

	completeAnimeCache := anilistapi.NewCompleteAnimeCache()
	anilistRateLimiter := limiter.NewAnilistLimiter()

	lfs := a.getLocalFiles() // Extract local files from the Files

	// +---------------------+
	// |   MediaContainer    |
	// +---------------------+

	// Garceslab Anime (issue #43): with forceMatch, every file gets the known media below, so the
	// matcher's choice is thrown away. Fetching the AniList prequel/sequel tree for it costs one
	// network request per related entry, throttled to 5 per 10 s by a fresh limiter on every
	// analysis: tens of seconds for a long franchise, on each auto-select candidate. The
	// hydrator only needs the forced media (it reads the tree only when no media is forced).
	var allMedia []*anilist.CompleteAnime
	if a.forceMatch {
		completeAnimeCache.Set(a.media.GetID(), a.media)
		allMedia = []*anilist.CompleteAnime{a.media}
	} else {
		tree := anilistapi.NewCompleteAnimeRelationTree()
		if err := anilistapi.FetchCompleteAnimeMediaTree(a.media, anilistapi.FetchMediaTreeAll, a.platformRef.Get().GetAnilistClient(), anilistRateLimiter, tree, completeAnimeCache); err != nil {
			return err
		}
		allMedia = tree.Values()
	}

	mc := matching.NewMediaContainer(&matching.MediaContainerOptions{
		AllMedia: matching.NormalizedMediaFromAnilistComplete(allMedia),
	})

	//scanLogger, _ := matching.NewScanLogger("./logs")

	// +---------------------+
	// |      Matcher        |
	// +---------------------+

	if !a.forceMatch {
		matcher := &matching.Matcher{
			LocalFiles:     lfs,
			MediaContainer: mc,
			Logger:         util.NewLogger(),
			ScanLogger:     nil,
			HookManager:    a.hooks,
		}

		err := matcher.MatchLocalFilesWithMedia()
		if err != nil {
			return err
		}
	}

	if a.forceMatch {
		for _, lf := range lfs {
			lf.MediaId = a.media.GetID()
		}
	}

	// +---------------------+
	// |    FileHydrator     |
	// +---------------------+

	fh := &matching.FileHydrator{
		LocalFiles:          lfs,
		AllMedia:            mc.NormalizedMedia,
		CompleteAnimeCache:  completeAnimeCache,
		PlatformRef:         a.platformRef,
		MetadataProviderRef: a.metadataProviderRef,
		AnilistRateLimiter:  anilistRateLimiter,
		Logger:              a.logger,
		ScanLogger:          nil,
		ForceMediaId:        map[bool]int{true: a.media.GetID(), false: 0}[a.forceMatch],
		HookManager:         a.hooks,
	}

	fh.HydrateMetadata()

	for _, af := range a.files {
		for _, lf := range lfs {
			if lf.Path == af.localFile.Path {
				af.localFile = lf // Update the local file in the File
				break
			}
		}
	}

	return nil
}

// NewVideoFiles creates a File for each video file in the torrent, keeping each file's
// original index so callers can still select it in the torrent's file list.
//
// Torrents often ship extra files whose names match an episode, such as "...S01E01...-thumb.jpg"
// next to "...S01E01....mkv". Without this filter the analyzer could pick the image as the
// episode file. If no file has a video extension, all files are kept (unchanged behaviour).
//
// Garceslab Anime: exported so auto-select can build unanalyzed files the same way (tests).
func NewVideoFiles(paths []string) []*File {
	files := make([]*File, 0, len(paths))
	for idx, p := range paths {
		if util.IsValidVideoExtension(filepath.Ext(p)) {
			files = append(files, newFile(idx, p))
		}
	}
	if len(files) == 0 {
		return lop.Map(paths, func(p string, idx int) *File {
			return newFile(idx, p)
		})
	}
	return files
}

// newFile creates a new File from a file path.
func newFile(idx int, path string) *File {
	path = filepath.ToSlash(path)

	return &File{
		index:     idx,
		path:      path,
		localFile: localfile.NewLocalFile(path, ""),
	}
}

func (a *Analyzer) getLocalFiles() []*localfile.LocalFile {
	files := make([]*localfile.LocalFile, len(a.files))
	for i, f := range a.files {
		files[i] = f.localFile
	}
	return files
}
