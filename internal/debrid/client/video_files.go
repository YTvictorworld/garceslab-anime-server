package debrid_client

import (
	"path/filepath"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/util"
)

// filterVideoFiles keeps the files with a video extension, in order. It was
// debrid.FilterVideoFiles until refactor step S-13: the debrid module's contracts can't import
// internal/util, and this package is its only user.
func filterVideoFiles(files []*debrid.TorrentItemFile) []*debrid.TorrentItemFile {
	var filtered []*debrid.TorrentItemFile
	for _, file := range files {
		ext := filepath.Ext(file.Name)
		if util.IsValidVideoExtension(ext) {
			filtered = append(filtered, file)
		}
	}
	return filtered
}
