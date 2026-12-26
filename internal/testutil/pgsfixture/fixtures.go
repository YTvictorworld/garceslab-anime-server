package pgsfixture

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/image/font/gofont/goregular"
)

// Video size of the generated test videos (scripts/fixtures/make-transcode-fixtures.sh): the
// image subtitles are drawn for it.
const (
	VideoWidth  = 1280
	VideoHeight = 720
)

// Line is a known subtitle: its text and when it shows.
type Line struct {
	Text       string
	Start, End time.Duration
}

// DialogueLines are the clean dialogue track's subtitles: white text with a black outline at the
// bottom, as most Blu-ray subtitles are. The later OCR test compares what it reads with them.
var DialogueLines = []Line{
	{Text: "The quick brown fox jumps over the lazy dog.", Start: 500 * time.Millisecond, End: 2500 * time.Millisecond},
	{Text: "Pack my box with five dozen liquor jugs!", Start: 3 * time.Second, End: 5500 * time.Millisecond},
}

// SignLines are the sign-like track's subtitles: slanted coloured text at the top, two objects at
// once, the kind of image subtitle the OCR must skip rather than show wrong.
var SignLines = []Line{
	{Text: "WELCOME TO THE FESTIVAL", Start: 1 * time.Second, End: 4 * time.Second},
	{Text: "Gate 7", Start: 1 * time.Second, End: 4 * time.Second},
}

// DialogueSets builds the dialogue track's display sets.
func DialogueSets() ([]DisplaySet, error) {
	var sets []DisplaySet
	for _, line := range DialogueLines {
		bitmap, err := RenderText(line.Text, 44, 3)
		if err != nil {
			return nil, err
		}
		b := bitmap.Bounds()
		sets = append(sets, DisplaySet{
			Start:   line.Start,
			End:     line.End,
			Palette: []Color{Transparent, White, Black},
			Objects: []Object{{X: (VideoWidth - b.Dx()) / 2, Y: VideoHeight - b.Dy() - 40, Bitmap: bitmap}},
		})
	}
	return sets, nil
}

// SignSets builds the sign-like track's display set: two objects in one set, both slanted.
func SignSets() ([]DisplaySet, error) {
	title, err := RenderText(SignLines[0].Text, 40, 2)
	if err != nil {
		return nil, err
	}
	title = Crop(Rotate(title, -8))
	gate, err := RenderText(SignLines[1].Text, 32, 2)
	if err != nil {
		return nil, err
	}
	gate = Crop(Rotate(gate, 12))
	return []DisplaySet{{
		Start:   SignLines[0].Start,
		End:     SignLines[0].End,
		Palette: []Color{Transparent, Yellow, Red},
		Objects: []Object{
			{X: 80, Y: 40, Bitmap: title},
			{X: VideoWidth - gate.Bounds().Dx() - 80, Y: 60, Bitmap: gate},
		},
	}}, nil
}

// WriteFiles writes dialogue.sup, signs.sup and the Go font (go-regular.ttf, attached to the ASS
// fixture) into dir.
func WriteFiles(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, build := range map[string]func() ([]DisplaySet, error){
		"dialogue.sup": DialogueSets,
		"signs.sup":    SignSets,
	} {
		sets, err := build()
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if err := Write(f, VideoWidth, VideoHeight, sets); err != nil {
			_ = f.Close()
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, "go-regular.ttf"), goregular.TTF, 0o644)
}
