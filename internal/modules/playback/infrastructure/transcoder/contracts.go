package mediastream

import contract "seanime/internal/modules/playback/contracts/mediastream"

// The media container types are the module's contract (refactor step S-15 (d) moved them to
// internal/modules/playback/contracts/mediastream); these names keep the transcoder's code
// unchanged.
type (
	StreamType     = contract.StreamType
	MediaContainer = contract.MediaContainer
)

const (
	StreamTypeTranscode = contract.StreamTypeTranscode
	StreamTypeOptimized = contract.StreamTypeOptimized
	StreamTypeDirect    = contract.StreamTypeDirect
)
