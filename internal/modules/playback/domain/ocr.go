package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// OCR of image subtitles (plan #100, §5): a PGS track becomes a text track, once per file, on the
// server's CPU. These are the rules without I/O: which file and track, which languages, which
// events are skipped (signs), which lines are kept (confidence), and the SRT that comes out.

// OCRMinConfidence is the mean word confidence (0–100) under which a recognised line is dropped
// rather than shown wrong (plan §5.5).
const OCRMinConfidence = 60

// OCRFile is the identity of a release's file: OCR runs once per file and track, whoever plays
// it. The same fields as the subtitle translation's file reference, so translation can find it.
type OCRFile struct {
	Provider string
	InfoHash string
	FileID   string
}

// Key is the file's stored key (it names the SRT files and the table rows).
func (f OCRFile) Key() string {
	sum := sha256.Sum256([]byte(strings.ToLower(f.Provider) + "\x00" + strings.ToLower(f.InfoHash) + "\x00" + f.FileID))
	return hex.EncodeToString(sum[:12])
}

// Valid reports whether the file is identified (a start without a release, a local file: no OCR).
func (f OCRFile) Valid() bool { return f.InfoHash != "" && f.FileID != "" }

// OCRTrackID is an OCR track's id in a session's track list and its routes: "ocr-3" is the OCR
// of track 3 of that session's own file (plan §8.4).
func OCRTrackID(track int64) string { return "ocr-" + strconv.FormatInt(track, 10) }

// ParseOCRTrackID reads an OCR track id ("ocr-3", or "ocr-3.srt" from a route).
func ParseOCRTrackID(id string) (int64, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSuffix(id, ".srt"), "ocr-")
	if !ok || rest == "" || len(rest) > 6 {
		return 0, false
	}
	n, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// OCRLanguage is Tesseract's language for a subtitle track's language tag: English, French or
// Spanish (the image's language data, plan §5.2); ok is false for any other language (no OCR).
func OCRLanguage(tag string) (string, bool) {
	t := strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(t, "-_"); i > 0 {
		t = t[:i]
	}
	switch t {
	case "eng", "en", "english":
		return "eng", true
	case "fre", "fra", "fr", "french":
		return "fra", true
	case "spa", "es", "spanish":
		return "spa", true
	}
	return "", false
}

// OCRTrackName is the OCR track's name in the players' menus: "English (OCR, automatic)".
func OCRTrackName(tesseractLang string) string {
	name := map[string]string{"eng": "English", "fra": "French", "spa": "Spanish"}[tesseractLang]
	if name == "" {
		name = strings.ToUpper(tesseractLang)
	}
	return name + " (OCR, automatic)"
}

// OCRTrackLanguage is the OCR track's language tag (ISO 639-2, as the file's tracks are tagged).
func OCRTrackLanguage(tesseractLang string) string {
	if tesseractLang == "fra" {
		return "fre"
	}
	return tesseractLang
}

// ImageSubtitleEvent is one display set of an image subtitle track, as decoded (plan §5.3 step 3).
type ImageSubtitleEvent struct {
	Start, End time.Duration
	// Objects is how many images the display set shows at once.
	Objects int
	// X, Y, Width, Height place its image on the canvas (CanvasWidth × CanvasHeight).
	X, Y, Width, Height       int
	CanvasWidth, CanvasHeight int
	// UnusualColour: its text colour is neither white/grey nor yellow (signs are often coloured).
	UnusualColour bool
}

// SignLike reports whether a display set looks like a sign rather than dialogue (plan §5.5):
// several objects at once, the upper part of the screen, or an unusual colour. Such events are
// skipped: recognising decorated, rotated or coloured text gives wrong lines.
func SignLike(e ImageSubtitleEvent) bool {
	if e.Objects > 1 || e.UnusualColour {
		return true
	}
	if e.CanvasHeight > 0 && e.Y+e.Height <= e.CanvasHeight/2 {
		return true // entirely in the upper half: not where dialogue goes
	}
	return false
}

// UsualSubtitleColour reports whether a text colour is the dialogue kind: white or light grey,
// or yellow.
func UsualSubtitleColour(r, g, b uint8) bool {
	maxc := max(r, g, b)
	minc := min(r, g, b)
	if maxc < 140 {
		return false // dark text: not the usual dialogue
	}
	if int(maxc)-int(minc) < 48 {
		return true // white or grey
	}
	// yellow: red and green high, blue low
	return r >= 160 && g >= 140 && int(b) < int(min(r, g))-60
}

// OCRLine is one recognised line with its words' mean confidence.
type OCRLine struct {
	Text       string
	Confidence float64
}

// ParseTesseractTSV reads `tesseract … tsv` output: words grouped into lines (block, paragraph,
// line), each line's text and its words' mean confidence. Empty words and the header are skipped.
func ParseTesseractTSV(tsv string) []OCRLine {
	type acc struct {
		words []string
		sum   float64
	}
	var order []string
	lines := map[string]*acc{}
	for i, row := range strings.Split(tsv, "\n") {
		if i == 0 && strings.HasPrefix(row, "level") {
			continue
		}
		cols := strings.Split(strings.TrimRight(row, "\r"), "\t")
		if len(cols) < 12 || cols[0] != "5" {
			continue // level 5 rows are words
		}
		word := strings.TrimSpace(cols[11])
		conf, err := strconv.ParseFloat(cols[10], 64)
		if word == "" || err != nil || conf < 0 {
			continue
		}
		key := cols[2] + "/" + cols[3] + "/" + cols[4]
		a, ok := lines[key]
		if !ok {
			a = &acc{}
			lines[key] = a
			order = append(order, key)
		}
		a.words = append(a.words, word)
		a.sum += conf
	}
	out := make([]OCRLine, 0, len(order))
	for _, k := range order {
		a := lines[k]
		out = append(out, OCRLine{Text: strings.Join(a.words, " "), Confidence: a.sum / float64(len(a.words))})
	}
	return out
}

// OCRCue is one subtitle of an OCR track.
type OCRCue struct {
	Start, End time.Duration
	Text       string
	// Top: the image was in the upper part of the screen (kept as an SRT position tag).
	Top bool
}

// KeepOCRLines returns the text of the lines confident enough (one per line), and how many were
// dropped.
func KeepOCRLines(lines []OCRLine) (string, int) {
	var kept []string
	dropped := 0
	for _, l := range lines {
		if l.Confidence < OCRMinConfidence || strings.TrimSpace(l.Text) == "" {
			dropped++
			continue
		}
		kept = append(kept, l.Text)
	}
	return strings.Join(kept, "\n"), dropped
}

// FormatSRT writes cues as SRT; a cue at the top gets the {\an8} position tag players understand.
func FormatSRT(cues []OCRCue) string {
	var b strings.Builder
	n := 0
	for _, c := range cues {
		if srtText(c.Text) == "" || c.End <= c.Start {
			continue
		}
		var cue strings.Builder
		fmt.Fprintf(&cue, "%d\n%s --> %s\n", n+1, srtTime(c.Start), srtTime(c.End))
		if c.Top {
			cue.WriteString(`{\an8}`)
		}
		cue.WriteString(srtText(c.Text))
		cue.WriteString("\n\n")
		if n >= OCRMaxCues || b.Len()+cue.Len() > OCRMaxSRTBytes {
			break // a track's text has a size limit
		}
		n++
		b.WriteString(cue.String())
	}
	return b.String()
}

// srtText makes recognised text safe inside one SRT cue: no blank line (which would end the cue
// and let the rest read as another cue) and no "-->" (which would read as a timing line).
func srtText(text string) string {
	text = strings.ReplaceAll(text, "\r", "")
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, strings.ReplaceAll(l, "-->", "->"))
		}
	}
	return strings.Join(lines, "\n")
}

// OCRMaxCues and OCRMaxSRTBytes cap an OCR track: more lines than any episode or film has, and a
// text far larger than theirs. Past them the rest of the track is left out.
const (
	OCRMaxCues     = 10_000
	OCRMaxSRTBytes = 2 << 20
)

// SortOCRCues returns the cues in time order (a copy; equal starts keep their order). Display
// sets come in file order, which a read from the viewer's position makes out of time order.
func SortOCRCues(cues []OCRCue) []OCRCue {
	out := append([]OCRCue(nil), cues...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

func srtTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// OCRState is an OCR track's state in the players' track lists (plan §8.3).
type OCRState string

const (
	OCRWorking OCRState = "working"
	OCRReady   OCRState = "ready"
	OCRFailed  OCRState = "failed"
)

// DefaultOCRTranslatable are the languages translation turns into Spanish (plan §6: English,
// French): an image track in one of them is worth recognising.
func DefaultOCRTranslatable() []string { return []string{"en", "fr"} }

// OCRMaxTrack is the highest track number the OCR reads: the Matroska demuxer selects tracks with
// a 64-bit mask (and its packets carry the number in one byte), so a larger one could never be
// read (and must never be stored under another number).
const OCRMaxTrack = 64

// OCRTrackSupported reports whether the OCR can read this track number.
func OCRTrackSupported(track int64) bool { return track > 0 && track <= OCRMaxTrack }

// NeedsOCR reports whether a file's subtitles call for OCR (plan §5.3 step 1): the chosen (or
// preferred) subtitle track is an image track, and no text track is in a preferred or
// translatable language. It returns the image track to recognise. Language tags compare across
// styles ("es", "spa", "es-419").
func NeedsOCR(subs []SubtitleStream, preferred, translatable []string) (SubtitleStream, bool) {
	// Tags compare across styles: "es", "spa" and "es-419" are all Spanish.
	key := func(tag string) string {
		if l, ok := OCRLanguage(tag); ok {
			return l
		}
		return strings.ToLower(strings.TrimSpace(tag))
	}
	inLangs := func(lang string, langs []string) bool {
		l := key(lang)
		for _, w := range langs {
			if key(w) == l {
				return true
			}
		}
		return false
	}
	for _, s := range subs {
		if s.Kind != SubtitleImage && !s.Forced && (inLangs(s.Language, preferred) || inLangs(s.Language, translatable)) {
			return SubtitleStream{}, false // a usable text track
		}
	}
	var best SubtitleStream
	found := false
	for _, s := range subs {
		if s.Kind != SubtitleImage || s.Forced {
			continue
		}
		if _, ok := OCRLanguage(s.Language); !ok || !OCRTrackSupported(s.Track) {
			continue
		}
		if !inLangs(s.Language, preferred) && !inLangs(s.Language, translatable) {
			continue
		}
		// the preferred language first, else the first translatable one
		if !found || (inLangs(s.Language, preferred) && !inLangs(best.Language, preferred)) {
			best, found = s, true
		}
	}
	return best, found
}
