package mkvparser

import matroska "seanime/internal/modules/playback/contracts/matroska"

// The metadata types are the module's contract (refactor step S-15 (c) moved them to
// internal/modules/playback/contracts/matroska); these names keep the parser's code unchanged.
type (
	Parser             = matroska.Parser
	TrackType          = matroska.TrackType
	AttachmentType     = matroska.AttachmentType
	TrackInfo          = matroska.TrackInfo
	ChapterInfo        = matroska.ChapterInfo
	AttachmentInfo     = matroska.AttachmentInfo
	CueInfo            = matroska.CueInfo
	Metadata           = matroska.Metadata
	Info               = matroska.Info
	TrackEntry         = matroska.TrackEntry
	VideoTrack         = matroska.VideoTrack
	AudioTrack         = matroska.AudioTrack
	ContentEncodings   = matroska.ContentEncodings
	ContentEncoding    = matroska.ContentEncoding
	ContentCompression = matroska.ContentCompression
	ChapterAtom        = matroska.ChapterAtom
	ChapterDisplay     = matroska.ChapterDisplay
	AttachedFile       = matroska.AttachedFile
	Block              = matroska.Block
	BlockGroup         = matroska.BlockGroup
	Cluster            = matroska.Cluster
	Tracks             = matroska.Tracks
	SubtitleEvent      = matroska.SubtitleEvent
)

const (
	TrackTypeVideo         = matroska.TrackTypeVideo
	TrackTypeAudio         = matroska.TrackTypeAudio
	TrackTypeSubtitle      = matroska.TrackTypeSubtitle
	TrackTypeLogo          = matroska.TrackTypeLogo
	TrackTypeButtons       = matroska.TrackTypeButtons
	TrackTypeComplex       = matroska.TrackTypeComplex
	TrackTypeUnknown       = matroska.TrackTypeUnknown
	AttachmentTypeFont     = matroska.AttachmentTypeFont
	AttachmentTypeSubtitle = matroska.AttachmentTypeSubtitle
	AttachmentTypeOther    = matroska.AttachmentTypeOther
	SubtitleTypeUnknown    = matroska.SubtitleTypeUnknown
	SubtitleTypeASS        = matroska.SubtitleTypeASS
	SubtitleTypeSSA        = matroska.SubtitleTypeSSA
	SubtitleTypeSRT        = matroska.SubtitleTypeSRT
	SubtitleTypeSTL        = matroska.SubtitleTypeSTL
	SubtitleTypeTTML       = matroska.SubtitleTypeTTML
	SubtitleTypeWEBVTT     = matroska.SubtitleTypeWEBVTT
)

var _ matroska.Parser = (*MetadataParser)(nil)
