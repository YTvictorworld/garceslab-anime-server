package playback

// OCR text tracks of image subtitles (#100 §5.4), for the modules that read subtitles as text (the
// subtitle translation treats a ready OCR track like any English or French text track).

// OCRFileRef is a release's file: the same identity as the translation's file reference.
type OCRFileRef struct {
	Provider string
	InfoHash string
	FileID   string
}

// OCRTrackInfo is a ready OCR track of a file.
type OCRTrackInfo struct {
	// Track is the image track it reads (its Matroska number).
	Track int64
	// Language is its ISO 639-2 tag ("eng", "fre", "spa").
	Language string
	// Name is its name in the players' menus ("English (OCR, automatic)").
	Name string
}

// OCRTracks reads a file's ready OCR tracks.
type OCRTracks interface {
	ReadyTracks(file OCRFileRef) []OCRTrackInfo
	// ReadySRT returns a ready track's text (false: no such ready track).
	ReadySRT(file OCRFileRef, track int64) ([]byte, bool)
}
