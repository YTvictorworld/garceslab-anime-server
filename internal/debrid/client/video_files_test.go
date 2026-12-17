package debrid_client

// Characterization test (refactor step S-13): filterVideoFiles (was debrid.FilterVideoFiles)
// keeps the files with a video extension, in order, whatever the case of the extension.

import (
	debrid "seanime/internal/modules/debrid/contracts"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFilterVideoFiles(t *testing.T) {
	files := []*debrid.TorrentItemFile{
		{ID: "0", Name: "ep01.mkv"},
		{ID: "1", Name: "ep01.ass"},
		{ID: "2", Name: "EP02.MP4"},
		{ID: "3", Name: "cover.jpg"},
		{ID: "4", Name: "ep03.m2ts"},
		{ID: "5", Name: "readme"},
		{ID: "6", Name: "ep04.webm"},
	}
	var ids []string
	for _, f := range filterVideoFiles(files) {
		ids = append(ids, f.ID)
	}
	assert.Equal(t, []string{"0", "2", "4", "6"}, ids)
	assert.Nil(t, filterVideoFiles(nil))
	assert.Nil(t, filterVideoFiles([]*debrid.TorrentItemFile{{Name: "notes.txt"}}))
}
