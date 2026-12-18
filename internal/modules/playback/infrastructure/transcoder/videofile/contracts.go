package videofile

import contract "seanime/internal/modules/playback/contracts/videofile"

// The media information types are the module's contract (refactor step S-15 (d) moved them to
// internal/modules/playback/contracts/videofile); these names keep the transcoder's code unchanged.
type (
	MediaInfo = contract.MediaInfo
	Video     = contract.Video
	Audio     = contract.Audio
	Subtitle  = contract.Subtitle
	Chapter   = contract.Chapter
	Quality   = contract.Quality
)

const (
	P240     = contract.P240
	P360     = contract.P360
	P480     = contract.P480
	P720     = contract.P720
	P1080    = contract.P1080
	P1440    = contract.P1440
	P4k      = contract.P4k
	P8k      = contract.P8k
	Original = contract.Original
)

// Qualities lists the qualities, without Original.
func Qualities() []Quality { return contract.Qualities() }
