package localfile_test

import (
	"fmt"
	"strconv"

	"seanime/internal/releases/localfile"
)

// The local-file helpers of the characterization tests (#165). They are copies of the ones in
// internal/library/entries/characterization_fakes_test.go, which the anime model tests still use:
// a test helper can't be shared between two packages.

// charFile builds a hydrated local file the way the scanner leaves it.
func charFile(mediaID int, path string, episode int, aniDBEpisode string, fileType localfile.LocalFileType) *localfile.LocalFile {
	lf := localfile.NewLocalFile(path, "/library")
	lf.MediaId = mediaID
	lf.Metadata = &localfile.LocalFileMetadata{Episode: episode, AniDBEpisode: aniDBEpisode, Type: fileType}
	return lf
}

func charMainFiles(mediaID int, title string, episodes ...int) []*localfile.LocalFile {
	ret := make([]*localfile.LocalFile, 0, len(episodes))
	for _, ep := range episodes {
		path := fmt.Sprintf("/library/%s/[Group] %s - %02d [1080p].mkv", title, title, ep)
		ret = append(ret, charFile(mediaID, path, ep, strconv.Itoa(ep), localfile.LocalFileTypeMain))
	}
	return ret
}
