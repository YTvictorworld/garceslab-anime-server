package matching

import (
	"fmt"
	"strings"
	"testing"

	"seanime/internal/catalog/anime"
	"seanime/internal/hook"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"seanime/internal/releases/localfile"
	"seanime/internal/testmocks"
	"seanime/internal/util"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime: the files of one group are hydrated in parallel. A hook that replaces the
// media of one file must only change that file. Before the fix every file wrote the media
// shared by the whole group, which is a data race (`go test -race` fails) and let one file's
// media leak into the others.
func TestFileHydrator_ParallelFilesKeepTheirOwnMedia(t *testing.T) {
	oldManager := hook.GlobalHookManager
	manager := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})
	hook.SetGlobalHookManager(manager)
	t.Cleanup(func() { hook.SetGlobalHookManager(oldManager) })

	const libraryPath = "/anime"
	const showID = 1001
	const episodeCount = 24
	const movieEpisode = 7

	tv := anilist.MediaFormatTv
	movie := anilist.MediaFormatMovie
	episodes := episodeCount
	show := &anime.NormalizedMedia{ID: showID, Format: &tv, Episodes: &episodes}
	movieEpisodes := 1
	movieMedia := &anime.NormalizedMedia{ID: showID, Format: &movie, Episodes: &movieEpisodes}

	movieFile := fmt.Sprintf("Show - %02d.mkv", movieEpisode)
	manager.OnScanLocalFileHydrationStarted().BindFunc(func(e hook_resolver.Resolver) error {
		event := e.(*ScanLocalFileHydrationStartedEvent)
		if event.LocalFile.Name == movieFile {
			event.Media = movieMedia
		}
		return event.Next()
	})

	lfs := make([]*localfile.LocalFile, 0, episodeCount)
	for ep := 1; ep <= episodeCount; ep++ {
		lf := localfile.NewLocalFile(fmt.Sprintf("%s/Show/Show - %02d.mkv", libraryPath, ep), libraryPath)
		lf.MediaId = showID
		lfs = append(lfs, lf)
	}

	fh := &FileHydrator{
		LocalFiles:  lfs,
		AllMedia:    []*anime.NormalizedMedia{show},
		PlatformRef: util.NewRef[platform.Platform](testmocks.NewFakePlatformBuilder().Build()),
		Logger:      util.NewLogger(),
	}
	fh.HydrateMetadata()

	for _, lf := range fh.LocalFiles {
		require.Equal(t, showID, lf.MediaId, lf.Name)
		require.Equal(t, localfile.LocalFileTypeMain, lf.Metadata.Type, lf.Name)
		if lf.Name == movieFile {
			// The hook turned this file's media into a movie: one episode.
			require.Equal(t, 1, lf.Metadata.Episode, lf.Name)
			continue
		}
		want := 0
		_, err := fmt.Sscanf(strings.TrimPrefix(lf.Name, "Show - "), "%02d.mkv", &want)
		require.NoError(t, err)
		require.Equal(t, want, lf.Metadata.Episode, "%s got another file's media", lf.Name)
	}
}
