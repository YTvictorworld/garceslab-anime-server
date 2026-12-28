package playback

// The OCR end to end on a generated file (#100 §5): a start's trigger reads the file's header
// behind a link, picks the image track, the worker recognises it with Tesseract and stores its
// SRT once. Runs with MEDIA_FIXTURES=1, ffmpeg and tesseract (English) installed:
//
//	MEDIA_FIXTURES=1 go test ./internal/modules/playback -run TestFixture_OCR -v

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"seanime/internal/modules/playback/application/ocrtracks"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/modules/playback/infrastructure/ocr"
	playbacksqlite "seanime/internal/modules/playback/infrastructure/sqlite"
	"seanime/internal/shared/sqlitex"
	"seanime/internal/testutil/pgsfixture"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestFixture_OCRFromAStartsLink(t *testing.T) {
	if os.Getenv("MEDIA_FIXTURES") != "1" {
		t.Skip("set MEDIA_FIXTURES=1 to run the OCR on a generated file")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	if err := (&ocr.Tesseract{}).Available(context.Background(), "eng"); err != nil {
		t.Skip("tesseract with English is not installed")
	}
	dir := t.TempDir()
	sets, err := pgsfixture.DialogueSets()
	require.NoError(t, err)
	sup := filepath.Join(dir, "dialogue.sup")
	f, err := os.Create(sup)
	require.NoError(t, err)
	require.NoError(t, pgsfixture.Write(f, pgsfixture.VideoWidth, pgsfixture.VideoHeight, sets))
	require.NoError(t, f.Close())
	mkv := filepath.Join(dir, "pgs.mkv")
	out, err := exec.Command("ffmpeg", "-y", "-v", "error", "-copyts",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=24:duration=6", "-i", sup,
		"-map", "0:v", "-map", "1:s", "-c:v", "libx264", "-preset", "ultrafast", "-c:s", "copy",
		"-metadata:s:s:0", "language=eng", mkv).CombinedOutput()
	require.NoError(t, err, "ffmpeg: %s", out)

	debrid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != "FAKE-DEBRID-TOKEN" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, mkv)
	}))
	defer debrid.Close()

	handle, err := openOCRTestDB(t, dir)
	require.NoError(t, err)
	defer handle.Close()
	require.NoError(t, handle.Gorm().AutoMigrate(&playbacksqlite.OcrTrack{}))
	logger := zerolog.Nop()
	o := &playbackOCR{engine: &ocr.Tesseract{}, logger: &logger, available: map[string]error{}, starts: map[string]playback.StreamEvent{}}
	var published []playback.OCRTrackReadyEvent
	o.publish = func(ev playback.OCRTrackReadyEvent) { published = append(published, ev) }
	changed := make(chan domain.OCRState, 8)
	o.svc = ocrtracks.New(ocrtracks.Options{
		Store:      playbacksqlite.NewOCRStore(handle.Gorm(), filepath.Join(dir, "playback-ocr"), 0),
		Recognizer: &ocr.Recognizer{Engine: o.engine},
		Changed: func(f domain.OCRFile, track int64, st domain.OCRState) {
			if st == domain.OCRReady {
				o.announceReady(f, track)
			}
			changed <- st
		},
	})
	o.svc.Start()
	defer o.svc.Close()

	file := domain.OCRFile{Provider: "torbox", InfoHash: "fixture", FileID: "1"}
	link := debrid.URL + "/pgs.mkv?token=FAKE-DEBRID-TOKEN"
	start := playback.StreamEvent{ClientID: "tv", ProfileID: 7, Provider: "torbox", InfoHash: "fixture", FileID: "1"}
	o.trigger(context.Background(), start, file, link, []string{"es"})
	require.Equal(t, domain.OCRWorking, <-changed)
	select {
	case st := <-changed:
		require.Equal(t, domain.OCRReady, st)
	case <-time.After(60 * time.Second):
		t.Fatal("the OCR didn't finish")
	}
	srt, state, err := o.svc.SRT(file, 2)
	require.NoError(t, err)
	require.Equal(t, domain.OCRReady, state)
	for _, line := range pgsfixture.DialogueLines {
		require.Contains(t, string(srt), line.Text)
	}
	t.Logf("OCR track:\n%s", srt)
	// The translation hears it, with the start that asked, and reads it through the contract.
	require.Equal(t, []playback.OCRTrackReadyEvent{{Stream: start, Track: 2}}, published)
	require.Empty(t, o.starts, "a start is forgotten once its track is announced")
	ready := o.ReadyTracks(playback.OCRFileRef(file))
	require.Equal(t, []playback.OCRTrackInfo{{Track: 2, Language: "eng", Name: "English (OCR, automatic)"}}, ready)
	text, ok := o.ReadySRT(playback.OCRFileRef(file), 2)
	require.True(t, ok)
	require.Equal(t, srt, text)

	// Once per file: a second start of the same file recognises nothing again.
	o.trigger(context.Background(), start, file, link, []string{"es"})
	select {
	case st := <-changed:
		t.Fatalf("recognised again (%s)", st)
	case <-time.After(2 * time.Second):
	}
}

// Review LOW 2: a start doesn't read the file's header again when the file is settled (its OCR
// failed lately and waits) or its header showed no OCR is needed.
func TestOCRTriggerSkipsSettledFiles(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	debrid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		http.Error(w, "gone", http.StatusGone)
	}))
	defer debrid.Close()
	dir := t.TempDir()
	handle, err := openOCRTestDB(t, dir)
	require.NoError(t, err)
	defer handle.Close()
	require.NoError(t, handle.Gorm().AutoMigrate(&playbacksqlite.OcrTrack{}))
	store := playbacksqlite.NewOCRStore(handle.Gorm(), filepath.Join(dir, "playback-ocr"), 0)
	logger := zerolog.Nop()
	o := &playbackOCR{engine: &ocr.Tesseract{}, logger: &logger, available: map[string]error{}, starts: map[string]playback.StreamEvent{}}
	o.svc = ocrtracks.New(ocrtracks.Options{Store: store, Recognizer: &ocr.Recognizer{Engine: o.engine}})

	failed := domain.OCRFile{Provider: "torbox", InfoHash: "failed", FileID: "1"}
	require.NoError(t, store.Save(ocrtracks.Record{File: failed, Track: 3, Lang: "eng", State: domain.OCRFailed, Failures: 1,
		RetryAfter: time.Now().Add(time.Hour)}, nil))
	o.trigger(context.Background(), playback.StreamEvent{}, failed, debrid.URL+"/a.mkv", nil)

	noNeed := domain.OCRFile{Provider: "torbox", InfoHash: "text-only", FileID: "1"}
	o.markNoOCR(noNeed, []string{"en"})
	o.trigger(context.Background(), playback.StreamEvent{}, noNeed, debrid.URL+"/b.mkv", []string{"eng"})

	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	require.Zero(t, requests, "no header read for a settled file (\"en\" and \"eng\" are the same preference)")
	mu.Unlock()

	// Review: whether a file needs OCR depends on the profile's languages, so another profile's
	// preference reads the header again.
	require.False(t, o.knownNoOCR(noNeed, []string{"fr"}))
	o.trigger(context.Background(), playback.StreamEvent{}, noNeed, debrid.URL+"/b.mkv", []string{"fr"})
	require.Eventually(t, func() bool { mu.Lock(); defer mu.Unlock(); return requests > 0 }, 5*time.Second, 10*time.Millisecond)

	o.markNoOCR(domain.OCRFile{Provider: "x", InfoHash: "y", FileID: "z"}, nil)
	require.LessOrEqual(t, len(o.noOCR), noOCRMax)
}

type failingRecognizer struct{}

func (failingRecognizer) Run(context.Context, ocrtracks.Job, func(context.Context) error, func([]domain.OCRCue, ocrtracks.Stats)) error {
	return errors.New("the link expired")
}

// Review LOW 6: a start kept for the "ready" event is forgotten when its track fails too, not
// only when it becomes ready.
func TestOCRStartIsForgottenWhenItsTrackFails(t *testing.T) {
	dir := t.TempDir()
	handle, err := openOCRTestDB(t, dir)
	require.NoError(t, err)
	defer handle.Close()
	require.NoError(t, handle.Gorm().AutoMigrate(&playbacksqlite.OcrTrack{}))
	logger := zerolog.Nop()
	o := &playbackOCR{engine: &ocr.Tesseract{}, logger: &logger, available: map[string]error{}, starts: map[string]playback.StreamEvent{}}
	failed := make(chan struct{}, 1)
	o.svc = ocrtracks.New(ocrtracks.Options{
		Store:      playbacksqlite.NewOCRStore(handle.Gorm(), filepath.Join(dir, "playback-ocr"), 0),
		Recognizer: failingRecognizer{},
		Changed: func(f domain.OCRFile, track int64, st domain.OCRState) {
			o.stateChanged(f, track, st)
			if st == domain.OCRFailed {
				failed <- struct{}{}
			}
		},
	})
	o.svc.Start()
	defer o.svc.Close()

	file := domain.OCRFile{Provider: "torbox", InfoHash: "abc", FileID: "1"}
	o.startsMu.Lock()
	o.starts[file.Key()] = playback.StreamEvent{ClientID: "tv"}
	o.startsMu.Unlock()
	_, err = o.enqueue(file, 3, "eng", nil, "")
	require.NoError(t, err)
	select {
	case <-failed:
	case <-time.After(ocrTestWait):
		t.Fatal("the track didn't fail")
	}
	o.startsMu.Lock()
	defer o.startsMu.Unlock()
	require.Empty(t, o.starts)
}

type droppingRecognizer struct{}

func (droppingRecognizer) Run(_ context.Context, _ ocrtracks.Job, _ func(context.Context) error, progress func([]domain.OCRCue, ocrtracks.Stats)) error {
	progress(nil, ocrtracks.Stats{Dropped: 3})
	return nil
}

// Test-server run (#100): a track that ended "ready" with nothing in it was handed to the
// translation at once. A ready track with no line kept is neither announced nor listed for it.
func TestOCRTrackWithoutLinesIsNotTranslated(t *testing.T) {
	dir := t.TempDir()
	handle, err := openOCRTestDB(t, dir)
	require.NoError(t, err)
	defer handle.Close()
	require.NoError(t, handle.Gorm().AutoMigrate(&playbacksqlite.OcrTrack{}))
	logger := zerolog.Nop()
	var published []playback.OCRTrackReadyEvent
	var pubMu sync.Mutex
	o := &playbackOCR{engine: &ocr.Tesseract{}, logger: &logger, available: map[string]error{}, starts: map[string]playback.StreamEvent{},
		publish: func(e playback.OCRTrackReadyEvent) { pubMu.Lock(); published = append(published, e); pubMu.Unlock() }}
	ready := make(chan struct{}, 1)
	o.svc = ocrtracks.New(ocrtracks.Options{
		Store:      playbacksqlite.NewOCRStore(handle.Gorm(), filepath.Join(dir, "playback-ocr"), 0),
		Recognizer: droppingRecognizer{},
		Changed: func(f domain.OCRFile, track int64, st domain.OCRState) {
			o.stateChanged(f, track, st)
			if st == domain.OCRReady {
				ready <- struct{}{}
			}
		},
	})
	o.svc.Start()
	defer o.svc.Close()

	file := domain.OCRFile{Provider: "torbox", InfoHash: "abc", FileID: "1"}
	o.startsMu.Lock()
	o.starts[file.Key()] = playback.StreamEvent{ClientID: "tv"}
	o.startsMu.Unlock()
	_, err = o.enqueue(file, 3, "eng", nil, "")
	require.NoError(t, err)
	select {
	case <-ready:
	case <-time.After(ocrTestWait):
		t.Fatal("the track didn't finish")
	}
	pubMu.Lock()
	require.Empty(t, published, "not announced to the translation")
	pubMu.Unlock()
	require.Empty(t, o.ReadyTracks(playback.OCRFileRef(file)))
	o.startsMu.Lock()
	require.Empty(t, o.starts)
	o.startsMu.Unlock()
}

// ocrTestWait bounds a wait for the OCR worker: a limit for a hang, not a speed. A full parallel
// run once took more than 5 s here while another package wrote gigabytes to the same disk
// (#376 review: the SQLite writes wait for fsync).
const ocrTestWait = 30 * time.Second

// openOCRTestDB opens a test database without fsync (synchronous OFF): these tests check the OCR's
// states, not durability, so the disk's load doesn't decide their timing.
func openOCRTestDB(t *testing.T, dir string) (*sqlitex.DB, error) {
	t.Helper()
	return sqlitex.Open(filepath.Join(dir, "seanime.db"), sqlitex.Options{Synchronous: "OFF"})
}
