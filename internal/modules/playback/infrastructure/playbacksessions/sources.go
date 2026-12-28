// Package playbacksessions adapts the server's parts to the playback sessions' use case
// (application/playbacksession, plan #100 step 10): the loopback source and the Matroska parser
// open a debrid file, the converter (cassette) repackages it, the side channel sends its
// subtitles, the native player is the side channel's sink, zerolog writes the decision log.
package playbacksessions

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"seanime/internal/modules/playback/application/playbacksession"
	matroska "seanime/internal/modules/playback/contracts/matroska"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/modules/playback/infrastructure/loopback"
	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	httputil "seanime/internal/util/http"

	"github.com/rs/zerolog"
)

// Sources opens debrid files on the loopback source.
type Sources struct {
	// Loopback returns the loopback source (made on first use).
	Loopback func() (*loopback.Server, error)
	Logger   *zerolog.Logger
}

// mapSourceError turns the loopback source's errors into the use case's (they never hold the
// link).
func mapSourceError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, loopback.ErrSourceExpired):
		return fmt.Errorf("%w", playbacksession.ErrSourceExpired)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%w: %v", playbacksession.ErrSourceUnreadable, err)
	}
	return fmt.Errorf("%w", playbacksession.ErrSourceUnreadable)
}

// Open registers link under id on the loopback source and reads its Matroska header through it
// (so the bytes read stay in the source's cache for ffmpeg).
func (s *Sources) Open(ctx context.Context, id, link string) (playbacksession.Source, error) {
	lb, err := s.Loopback()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", playbacksession.ErrSourceUnreadable, err)
	}
	up := loopback.NewHTTPUpstream(link, nil, nil)
	size, err := up.Size(ctx)
	if err != nil {
		return nil, mapSourceError(err)
	}
	input, err := lb.Register(id, up)
	if err != nil {
		return nil, mapSourceError(err)
	}
	src := &source{lb: lb, id: id, input: input, size: size}
	header, err := src.OpenReader()
	if err != nil {
		src.Close()
		return nil, mapSourceError(err)
	}
	src.header = header
	logger := s.Logger
	if logger == nil {
		logger = new(zerolog.Nop())
	}
	src.parser = mkvparser.NewMetadataParser(header, logger)
	md := src.parser.GetMetadata(ctx)
	if md == nil || md.Error != nil {
		failure := lb.Failure(id)
		src.Close()
		if failure != nil {
			return nil, mapSourceError(failure)
		}
		return nil, fmt.Errorf("%w: not a Matroska file the server can read", playbacksession.ErrSourceUnreadable)
	}
	src.metadata = md
	src.desc = domain.DescribeSource(mkvparser.SourceHeader(md, size))
	return src, nil
}

type source struct {
	lb       *loopback.Server
	id       string
	input    string
	size     int64
	header   io.ReadSeekCloser
	parser   *mkvparser.MetadataParser
	metadata *matroska.Metadata
	desc     domain.Source
	once     sync.Once
}

func (s *source) Description() domain.Source   { return s.desc }
func (s *source) Metadata() *matroska.Metadata { return s.metadata }
func (s *source) Parser() matroska.Parser      { return s.parser }
func (s *source) Input() string                { return s.input }
func (s *source) Size() int64                  { return s.size }

// OpenReader reads the file through the loopback source (Go's HTTP client never sends a
// loopback request through a proxy).
func (s *source) OpenReader() (io.ReadSeekCloser, error) {
	return httputil.NewLazyHttpReadSeekerFromURLWithHeaders(s.input, nil)
}

func (s *source) Failure() error { return mapSourceError(s.lb.Failure(s.id)) }

func (s *source) Close() {
	s.once.Do(func() {
		if s.header != nil {
			_ = s.header.Close()
		}
		s.lb.Unregister(s.id)
	})
}
