package domain

// Device-aware ranking of auto-select's candidates (plan #100, §6). Nothing is dropped for its
// codecs or its subtitle language any more: the candidates are ranked.
//
//  1. Plays here cheaply: the device plays the file as it is, or the server only repackages it or
//     converts its audio (no conversion slot, no GPU). These count as one group.
//  2. Within it, subtitles: a track in a preferred language the device draws as it is; then a
//     text track in a language translation turns into the preferred one; then other text tracks;
//     then an image track in a preferred or translatable language (OCR makes it text); then none.
//  3. Then the files that need their video converted (a GPU conversion slot), by the same
//     subtitle order. A file whose fit isn't known (its tracks weren't read) ranks between the two.
//  4. Within each, today's order (the name-based ranking); playing directly before repackaged only
//     as a last tie-break.

// Fit is how a file plays on the requesting device (the playback decision with quality
// "original"): "direct", "repackaged" (remux or audio conversion), "converted" (video
// conversion), or "" when unknown.
type Fit string

const (
	FitUnknown    Fit = ""
	FitDirect     Fit = "direct"
	FitRepackaged Fit = "repackaged"
	FitConverted  Fit = "converted"
)

// Group is a candidate's playback group: lower ranks first.
type Group int

const (
	GroupPlaysHere       Group = 0 // direct or repackaged
	GroupFitUnknown      Group = 1 // tracks not read
	GroupNeedsConversion Group = 2 // the video must be converted
)

// GroupOf is the group of a fit.
func GroupOf(f Fit) Group {
	switch f {
	case FitDirect, FitRepackaged:
		return GroupPlaysHere
	case FitConverted:
		return GroupNeedsConversion
	}
	return GroupFitUnknown
}

// Subtitle levels: lower ranks first.
const (
	SubtitlesPreferredDub     = 0 // an audio track in a preferred dub language (kept from today's rule)
	SubtitlesPreferred        = 1 // a preferred language the device draws as it is
	SubtitlesTranslatable     = 2 // a text track translation turns into the preferred language
	SubtitlesOtherText        = 3 // another text track
	SubtitlesImageToRecognise = 4 // an image track in a preferred or translatable language (OCR)
	SubtitlesNone             = 5 // no usable subtitles (or unknown)
)

// SubtitleTrack is what the ranking needs of a subtitle track.
type SubtitleTrack struct {
	// Languages are the track's canonical language keys ("es", "en").
	Languages []string
	// Text: a text track (ASS, SRT, WebVTT…); Image: an image track (PGS, VobSub). A track of an
	// unknown kind is neither.
	Text, Image bool
	// Full: a full track, not forced and without an ignored label ("Signs & Songs").
	Full bool
}

// DefaultTranslatable are the languages translation turns into the preferred one when the
// caller names none (plan §6: English, French).
func DefaultTranslatable() []string { return []string{"en", "fr"} }

// SubtitleLevel is the best subtitle level the tracks give on a device: drawsImage says whether
// it draws image subtitles itself (a browser does; the TV needs them recognised as text).
func SubtitleLevel(tracks []SubtitleTrack, preferred, translatable []string, drawsImage bool) int {
	if translatable == nil {
		translatable = DefaultTranslatable()
	}
	best := SubtitlesNone
	for _, t := range tracks {
		if !t.Full {
			continue
		}
		in := func(list []string) bool {
			for _, l := range t.Languages {
				for _, w := range list {
					if l == w {
						return true
					}
				}
			}
			return false
		}
		level := SubtitlesNone
		switch {
		case in(preferred) && (t.Text || (t.Image && drawsImage)):
			level = SubtitlesPreferred
		case t.Text && in(translatable):
			level = SubtitlesTranslatable
		case t.Text:
			level = SubtitlesOtherText
		case t.Image && (in(preferred) || in(translatable)):
			level = SubtitlesImageToRecognise
		}
		best = min(best, level)
	}
	return best
}

// Rank is what the device-aware rules compare of a candidate.
type Rank struct {
	Group     Group
	Subtitles int
	Fit       Fit
}

// CompareRank orders two candidates by group, then subtitles: negative when a ranks first,
// positive when b does, 0 when these rules don't decide (today's order then does).
func CompareRank(a, b Rank) int {
	if a.Group != b.Group {
		return int(a.Group) - int(b.Group)
	}
	return a.Subtitles - b.Subtitles
}

// CompareDirect is the last tie-break: playing directly before being repackaged.
func CompareDirect(a, b Rank) int {
	ad, bd := a.Fit == FitDirect, b.Fit == FitDirect
	switch {
	case ad && !bd:
		return -1
	case bd && !ad:
		return 1
	}
	return 0
}
