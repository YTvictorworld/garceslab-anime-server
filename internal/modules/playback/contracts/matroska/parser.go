package matroska

import (
	"context"
	"io"
)

// Parser reads a Matroska file's metadata and its subtitle events. The players keep it in their
// playback info (infrastructure/matroska's MetadataParser implements it).
type Parser interface {
	// GetMetadata parses the file's metadata once and returns it.
	GetMetadata(ctx context.Context) *Metadata
	// ExtractSubtitles streams the subtitle events from offset, starting backoffBytes earlier and
	// skipping events before seekTargetTime.
	ExtractSubtitles(ctx context.Context, newReader io.ReadSeekCloser, offset int64, backoffBytes int64, seekTargetTime float64) (<-chan *SubtitleEvent, <-chan error, <-chan struct{})
}
