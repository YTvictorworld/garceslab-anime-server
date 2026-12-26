package sqlite

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"seanime/internal/modules/playback/application/ocrtracks"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/shared/sqlitex"

	"github.com/stretchr/testify/require"
)

func newOCRStore(t *testing.T, maxBytes int64) (*OCRStore, string) {
	t.Helper()
	handle, err := sqlitex.Open(filepath.Join(t.TempDir(), "ocr_test.db"), sqlitex.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = handle.Close() })
	require.NoError(t, handle.Gorm().AutoMigrate(&OcrTrack{}))
	dir := filepath.Join(t.TempDir(), "playback-ocr")
	return NewOCRStore(handle.Gorm(), dir, maxBytes), dir
}

var ocrFile = domain.OCRFile{Provider: "torbox", InfoHash: "abc", FileID: "3"}

// A track's row and SRT: the state as it goes, the text written atomically, read back by file
// and track.
func TestOCRStore(t *testing.T) {
	s, dir := newOCRStore(t, 0)
	_, ok := s.Get(ocrFile, 4)
	require.False(t, ok)

	require.NoError(t, s.SetState(ocrtracks.Record{File: ocrFile, Track: 4, Lang: "eng", State: domain.OCRWorking}))
	r, ok := s.Get(ocrFile, 4)
	require.True(t, ok)
	require.Equal(t, domain.OCRWorking, r.State)
	srt, err := s.ReadSRT(ocrFile, 4)
	require.NoError(t, err)
	require.Empty(t, srt, "nothing recognised yet")

	text := []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n\n")
	require.NoError(t, s.Save(ocrtracks.Record{File: ocrFile, Track: 4, Lang: "eng", State: domain.OCRReady,
		Stats: ocrtracks.Stats{Kept: 1, Dropped: 2, Skipped: 3}}, text))
	r, ok = s.Get(ocrFile, 4)
	require.True(t, ok)
	require.Equal(t, domain.OCRReady, r.State)
	require.Equal(t, ocrtracks.Stats{Kept: 1, Dropped: 2, Skipped: 3}, r.Stats)
	require.EqualValues(t, len(text), r.Bytes)
	require.Equal(t, ocrFile.Key(), r.File.Key())
	srt, err = s.ReadSRT(ocrFile, 4)
	require.NoError(t, err)
	require.Equal(t, text, srt)
	entries, _ := os.ReadDir(dir)
	require.Len(t, entries, 1, "no temporary file left")

	require.NoError(t, s.SetState(ocrtracks.Record{File: ocrFile, Track: 5, Lang: "spa", State: domain.OCRWorking}))
	require.Len(t, s.List(ocrFile), 2)
	require.Empty(t, s.List(domain.OCRFile{Provider: "torbox", InfoHash: "abc", FileID: "9"}), "another file")
}

// The folder keeps under its cap: the least recently read finished tracks go first, never the
// one just saved nor one still being recognised.
func TestOCRStoreSizeCap(t *testing.T) {
	s, _ := newOCRStore(t, 130)
	now := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return now }
	big := make([]byte, 40)
	save := func(track int64, state domain.OCRState) {
		require.NoError(t, s.Save(ocrtracks.Record{File: ocrFile, Track: track, Lang: "eng", State: state}, big))
		now = now.Add(time.Minute)
	}
	save(1, domain.OCRReady)
	save(2, domain.OCRWorking)
	save(3, domain.OCRReady)
	s.Touch(ocrFile, 1) // read lately: kept over 3
	now = now.Add(time.Minute)
	save(4, domain.OCRReady) // 160 bytes > 130: the least recently read finished one goes (3)
	_, ok := s.Get(ocrFile, 3)
	require.False(t, ok, "the least recently read finished track was removed")
	for _, keep := range []int64{1, 2, 4} {
		_, ok := s.Get(ocrFile, keep)
		require.True(t, ok, "track %d", keep)
	}
	srt, err := s.ReadSRT(ocrFile, 3)
	require.NoError(t, err)
	require.Empty(t, srt, "its file too")
}
