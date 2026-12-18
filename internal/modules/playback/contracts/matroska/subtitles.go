package matroska

// SubtitleEvent holds information for a single subtitle entry.
type SubtitleEvent struct {
	TrackNumber uint64            `json:"trackNumber"`
	Text        string            `json:"text"`      // Content
	StartTime   float64           `json:"startTime"` // Start time in seconds
	Duration    float64           `json:"duration"`  // Duration in seconds
	CodecID     string            `json:"codecID"`   // e.g., "S_TEXT/ASS", "S_TEXT/UTF8"
	ExtraData   map[string]string `json:"extraData,omitempty"`

	HeadPos int64 `json:"-"` // Position in the stream
}

// The subtitle formats (DetectSubtitleType, the video core's ConvertSubsTo).
const (
	SubtitleTypeUnknown = iota
	SubtitleTypeASS
	SubtitleTypeSSA
	SubtitleTypeSRT
	SubtitleTypeSTL
	SubtitleTypeTTML
	SubtitleTypeWEBVTT
)
