package playbacksessions

import (
	matroska "seanime/internal/modules/playback/contracts/matroska"
	"sync/atomic"

	"seanime/internal/modules/playback/application/playbacksession"
	"seanime/internal/modules/playback/infrastructure/transcoder/sidechannel"

	"github.com/rs/zerolog"
)

// Subtitles starts side channels that send to Sink (the native player).
type Subtitles struct {
	Sink   sidechannel.Sink
	Logger *zerolog.Logger
}

// Start makes the session's side channel; nothing is read until its first Seek.
func (s *Subtitles) Start(clientID, playbackID string, src playbacksession.Source, generations *atomic.Int64) playbacksession.SubtitleChannel {
	seconds := 0.0
	var cues []*matroska.CueInfo
	if md := src.Metadata(); md != nil {
		seconds, cues = md.Duration, md.Cues
	}
	return sidechannel.New(sidechannel.Options{
		ClientID:   clientID,
		PlaybackID: playbackID,
		Parser:     src.Parser(),
		Open:       pacedOpen(src.OpenReader, cues, src.Size(), seconds), // paced by media time

		Sink:        s.Sink,
		FileSize:    src.Size(),
		Logger:      s.Logger,
		Generations: generations,
	})
}

// Logger writes the decision log.
type Logger struct {
	Log *zerolog.Logger
}

// Decision logs one decision on one line: never a link or a token.
func (l *Logger) Decision(d playbacksession.DecisionLog) {
	if l.Log == nil {
		return
	}
	ev := l.Log.Info().
		Str("session", d.SessionID).
		Str("clientId", d.ClientID).
		Str("path", string(d.Path)).
		Str("quality", string(d.Quality)).
		Str("preset", d.Preset).
		Str("network", string(d.Network)).
		Str("source", d.Source).
		Strs("reasons", d.Reasons)
	if d.Notice != "" {
		ev = ev.Str("notice", d.Notice)
	}
	if d.Path != "direct" {
		// The side channel reads the file from each seek, paced like the converter, through the
		// loopback source's cache.
		ev = ev.Str("subtitles", "read from the file from each seek, paced")
	}
	ev.Msg("playback: Chose how this device plays the file")
}
