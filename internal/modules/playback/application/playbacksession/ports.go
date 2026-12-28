// Package playbacksession is the use case of a browser's playback session (plan #100, §3.6 and
// §8, step 10): it chooses how a debrid stream plays on the device (domain.DecidePath), opens a
// repackaging session on the server's converter when the device can't play the file as it is,
// keeps its subtitles coming (the side channel), signs its links for the viewer that opened it,
// and ends it with its viewer, on DELETE, or after a minute without requests.
//
// The converted rung (domain.PathFull) is step 12's: until then a decision that needs it steps
// down to the original when the device can play it, or answers CONVERSION_UNAVAILABLE.
package playbacksession

import (
	"context"
	"io"
	"sync/atomic"
	"time"

	matroska "seanime/internal/modules/playback/contracts/matroska"
	"seanime/internal/modules/playback/domain"
)

// Source is a debrid file opened for one session: registered on the server's loopback source,
// its Matroska header read through it.
type Source interface {
	// Description is the file's description from its header.
	Description() domain.Source
	// Metadata is the parsed header (the player's track menus).
	Metadata() *matroska.Metadata
	// Parser reads the file's subtitle events (the side channel).
	Parser() matroska.Parser
	// Input is what ffmpeg reads: the loopback URL (it holds the session's secret).
	Input() string
	// OpenReader returns a new reader of the file through the loopback source's cache.
	OpenReader() (io.ReadSeekCloser, error)
	// Size is the file's length in bytes.
	Size() int64
	// Failure is ErrSourceExpired once the debrid link stopped working, nil otherwise.
	Failure() error
	// Close unregisters the file from the loopback source and drops its cache.
	Close()
}

// Sources opens debrid files for sessions.
type Sources interface {
	// Open registers link under id and reads its header. Its errors wrap ErrSourceExpired or
	// ErrSourceUnreadable and never hold the link.
	Open(ctx context.Context, id, link string) (Source, error)
}

// Transcoder is the server's converter, by session key.
type Transcoder interface {
	// Open prepares a repackaging session (remux or audio decision) of the file at input.
	Open(key, input string, src domain.Source, d domain.Decision) error
	Master(ctx context.Context, key, token string) (string, error)
	VideoIndex(ctx context.Context, key, quality, token string) (string, error)
	AudioIndex(ctx context.Context, key string, audio int32, token string) (string, error)
	// VideoSegment and AudioSegment return the path of a finished segment.
	VideoSegment(ctx context.Context, key, quality string, seg int32) (string, error)
	AudioSegment(ctx context.Context, key string, audio, seg int32) (string, error)
	// Qualities and AudioIndexes are the session's quality names and audio stream indexes.
	Qualities(key string) []string
	AudioIndexes(key string) []int32
	// Close ends the session (its ffmpeg and segments); its key is refused afterwards.
	Close(key string)
}

// ConversionBudget says whether a conversion may start (plan #100 §4.4): the owner's limit of
// simultaneous conversions, the heat, the GPU's self-check; and, before each ffmpeg, the video
// memory.
type ConversionBudget interface {
	// Acquire takes a conversion slot for the session (one per session, however many tiers it
	// switches between: acquiring again returns its slot). With wait it queues up to the budget's
	// limit (onQueue hears how many are ahead) when every slot is taken. Its errors wrap
	// ErrConversionBusy, ErrConversionHot or ErrConversionUnavailable. release frees the slot
	// (once).
	Acquire(ctx context.Context, sessionID string, wait bool, onQueue func(ahead int)) (release func(), err error)
}

// Subtitles starts the side channel of a session.
type Subtitles interface {
	Start(clientID, playbackID string, src Source, generations *atomic.Int64) SubtitleChannel
}

// SubtitleChannel sends a session's subtitle events from where the player is.
type SubtitleChannel interface {
	Seek(seconds float64) int64
	Close()
}

// Tokens signs and checks the session's links.
type Tokens interface {
	Sign(sessionID, clientID, prefix string, ttl time.Duration) string
	Verify(token, sessionID, clientID, prefix, path string) error
}

// Logger writes the decision log line (never a link or a token).
type Logger interface {
	Decision(line DecisionLog)
}

// DecisionLog is one decision, for the log: the path, the quality, the client's preset, a short
// summary of the file and the reasons.
type DecisionLog struct {
	SessionID string
	ClientID  string
	Path      domain.Path
	Quality   domain.Quality
	Preset    string
	Network   domain.Network
	Source    string
	Reasons   []string
	Notice    string
}
