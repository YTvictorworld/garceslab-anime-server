package ocrsource

import (
	"context"
	"errors"
	"testing"
	"time"

	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"

	"github.com/stretchr/testify/require"
)

type fakeInner struct{ lines []int }

func (f *fakeInner) Tracks(context.Context, domain.FileRef) (application.FileTracks, error) {
	return application.FileTracks{Tracks: []domain.Track{{Number: 3, Codec: "S_HDMV/PGS", Languages: []string{"en"}}}}, nil
}
func (f *fakeInner) Lines(_ context.Context, _ domain.FileRef, track int, _ time.Duration, _ func([]domain.Line) error) error {
	f.lines = append(f.lines, track)
	return nil
}
func (f *fakeInner) CachedTracks(context.Context, domain.FileRef) ([]domain.Track, bool) {
	return []domain.Track{{Number: 3, Codec: "S_HDMV/PGS", Languages: []string{"en"}}}, true
}

type fakeOCR struct{ ready bool }

var file = domain.FileRef{Provider: "torbox", InfoHash: "abc", FileID: "1", FilePath: "/e.mkv"}

func (o fakeOCR) ReadyTracks(f playback.OCRFileRef) []playback.OCRTrackInfo {
	if !o.ready || f != (playback.OCRFileRef{Provider: "torbox", InfoHash: "abc", FileID: "1"}) {
		return nil
	}
	return []playback.OCRTrackInfo{{Track: 3, Language: "eng", Name: "English (OCR, automatic)"}}
}
func (o fakeOCR) ReadySRT(_ playback.OCRFileRef, track int64) ([]byte, bool) {
	if !o.ready || track != 3 {
		return nil, false
	}
	return []byte("1\n00:00:03,000 --> 00:00:05,500\n{\\an8}Pack my box\n\n2\n00:00:00,500 --> 00:00:02,500\nThe quick brown fox\n\n"), true
}

// A file whose English subtitles are only images has no source for the translation until its OCR
// track is ready; then the OCR track is the source, read from its SRT (#100 §5.4).
func TestOCRTrackIsATranslationSource(t *testing.T) {
	inner := &fakeInner{}
	before := New(inner, fakeOCR{})
	ft, err := before.Tracks(context.Background(), file)
	require.NoError(t, err)
	require.Equal(t, domain.DecisionNoSource, domain.Decide(ft.Tracks, domain.DecideOptions{}).State)

	s := New(inner, fakeOCR{ready: true})
	ft, err = s.Tracks(context.Background(), file)
	require.NoError(t, err)
	d := domain.Decide(ft.Tracks, domain.DecideOptions{})
	require.Equal(t, domain.DecisionTranslate, d.State)
	require.Equal(t, domain.Track{Number: TrackBase + 3, Codec: domain.CodecSRT, Languages: []string{"en"}, Name: "English (OCR, automatic)"}, d.Source)
	cached, ok := s.CachedTracks(context.Background(), file)
	require.True(t, ok)
	require.Len(t, cached, 2)

	var got []domain.Line
	require.NoError(t, s.Lines(context.Background(), file, d.Source.Number, -1, func(l []domain.Line) error { got = append(got, l...); return nil }))
	require.Len(t, got, 2)
	require.Equal(t, "The quick brown fox", got[0].Text)
	require.Equal(t, 500*time.Millisecond, got[0].Start)
	require.Equal(t, `{\an8}Pack my box`, got[1].Text)
	require.Empty(t, inner.lines, "the file isn't read for an OCR track")

	require.NoError(t, s.Lines(context.Background(), file, 3, -1, func([]domain.Line) error { return nil }))
	require.Equal(t, []int{3}, inner.lines, "the file's own tracks still come from the file")

	err = New(inner, fakeOCR{}).Lines(context.Background(), file, TrackBase+3, -1, func([]domain.Line) error { return nil })
	require.True(t, errors.Is(err, application.ErrSourceNotReady), "an OCR track that isn't ready (any more)")
	// Test-server run: an old ready-but-empty OCR track ("no SRT cues found") is not ready either,
	// never a format error retried every few seconds.
	err = New(inner, emptyOCR{}).Lines(context.Background(), file, TrackBase+3, -1, func([]domain.Line) error { return nil })
	require.True(t, errors.Is(err, application.ErrSourceNotReady), err)
	require.Len(t, New(inner, nil).ocrTracks(file), 0)
}

// emptyOCR has a "ready" track with no text (stored before the OCR's empty-track fix).
type emptyOCR struct{ fakeOCR }

func (emptyOCR) ReadySRT(playback.OCRFileRef, int64) ([]byte, bool) { return []byte("\n"), true }
