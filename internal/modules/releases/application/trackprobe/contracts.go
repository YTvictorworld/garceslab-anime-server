package trackprobe

import releases "seanime/internal/modules/releases/contracts"

// The probe's result types are the releases module's contract (refactor step S-14): the
// auto-select and the debrid client share them. These names keep them as they were here.
type (
	// Track is one audio or subtitle track.
	Track = releases.Track
	// Tracks is the result of a probe.
	Tracks = releases.Tracks
	// VideoTrack is the contract's VideoTrack.
	VideoTrack = releases.VideoTrack
	// Kind tells whether a subtitle track is text or images.
	Kind = releases.Kind
)

const (
	KindText    = releases.KindText
	KindImage   = releases.KindImage
	KindUnknown = releases.KindUnknown
)

// The cache implements the contract's TrackProbeCache.
var _ releases.TrackProbeCache = (*Cache)(nil)
