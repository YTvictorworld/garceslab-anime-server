// Package mediastream holds what the transcoder answers: the media container of a local file that
// is played directly or transcoded, and how to play it. The types were in internal/mediastream;
// refactor step S-15 (d) moved them to the playback module's contracts, so the transcoder port
// (internal/player) and the routes can return them. TypeScript names keep Mediastream_.
package mediastream

import "seanime/internal/modules/playback/contracts/videofile"

const (
	StreamTypeTranscode StreamType = "transcode" // On-the-fly transcoding
	StreamTypeOptimized StreamType = "optimized" // Pre-transcoded
	StreamTypeDirect    StreamType = "direct"    // Direct streaming
)

type (
	StreamType string

	MediaContainer struct {
		Filepath   string               `json:"filePath"`
		Hash       string               `json:"hash"`
		StreamType StreamType           `json:"streamType"` // Tells the frontend how to play the media.
		StreamUrl  string               `json:"streamUrl"`  // The relative endpoint to stream the media.
		MediaInfo  *videofile.MediaInfo `json:"mediaInfo"`
		//Metadata  *Metadata       `json:"metadata"`
		// todo: add more fields (e.g. metadata)
	}
)
