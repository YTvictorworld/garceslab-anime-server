package releases

import (
	"context"
	"time"

	debrid "seanime/internal/modules/debrid/contracts"
)

// Kind tells whether a subtitle track is text (can be read and machine
// translated as is) or images (would need OCR first).
type Kind string

const (
	KindText    Kind = "text"
	KindImage   Kind = "image"
	KindUnknown Kind = "unknown"
)

type (
	// Track is one audio or subtitle track.
	Track struct {
		Languages []string `json:"languages,omitempty"` // canonical keys, see Normalize
		Name      string   `json:"name,omitempty"`
		Forced    bool     `json:"forced,omitempty"`
		// Number is the Matroska TrackNumber (0 in cache entries older than v2).
		Number uint64 `json:"number,omitempty"`
		// CodecID is the Matroska CodecID ("S_TEXT/ASS", "S_HDMV/PGS", "A_AAC", …);
		// empty when the file has none or the cache entry is older than v2.
		CodecID string `json:"codecId,omitempty"`
		// Kind is set on subtitle tracks only (text, image or unknown).
		Kind Kind `json:"kind,omitempty"`
		// Channels is an audio track's channel count (0: unknown, or a cache entry older than v4).
		Channels int `json:"channels,omitempty"`
	}

	// VideoTrack is the file's first video track (Garceslab Anime #100, cache v4): what the
	// playback decision needs to know whether a device plays it as it is.
	VideoTrack struct {
		CodecID string `json:"codecId,omitempty"`
		// CodecPrivate is the Matroska CodecPrivate (the profile and bit depth are read from it).
		CodecPrivate []byte `json:"codecPrivate,omitempty"`
		Width        int    `json:"width,omitempty"`
		Height       int    `json:"height,omitempty"`
	}

	// Tracks is the result of a probe.
	Tracks struct {
		Audio     []Track `json:"audio,omitempty"`
		Subtitles []Track `json:"subtitles,omitempty"`
		// NotMatroska: the file isn't an MKV (e.g. MP4), so its tracks are unknown.
		NotMatroska bool `json:"notMatroska,omitempty"`
		// DurationMs is the file's length from the Segment Info (Garceslab Anime,
		// cache v3), in milliseconds; 0 when the header has none.
		DurationMs int64 `json:"durationMs,omitempty"`
		// DurationUnknown: read from a cache entry older than v3, which never
		// looked for the duration (DurationMs is 0 for that reason, not because
		// the file has none). Not stored: the entry's version says it.
		DurationUnknown bool `json:"-"`
		// Video is the first video track (nil: none, or VideoUnknown).
		Video *VideoTrack `json:"video,omitempty"`
		// VideoUnknown: read from a cache entry older than v4, which never kept the video track
		// or the audio channels. Not stored: the entry's version says it.
		VideoUnknown bool `json:"-"`
		// CodecsUnknown: read from a cache entry older than v2, which kept only
		// languages, names and the forced flag (Number, CodecID and Kind are
		// empty). Not stored: the entry's version says it.
		CodecsUnknown bool `json:"-"`
	}
)

// TrackProbeCache keeps the probe results on disk (the track probe's cache).
type TrackProbeCache interface {
	Get(key string) (*Tracks, bool)
	Put(key string, tracks *Tracks) error
}

// TrackPreference is what the requesting profile wants to hear and read.
type TrackPreference struct {
	Subtitles     []string // canonical language keys, in order
	Dub           []string // audio languages preferred over Japanese
	IgnoredLabels []string // lowercased subtitle name parts that don't count ("signs")
}

// IsEmpty tells whether there is nothing to look for.
func (p TrackPreference) IsEmpty() bool {
	return len(p.Subtitles) == 0 && len(p.Dub) == 0
}

// TrackProbeOptions turn on the subtitle-aware step of a debrid auto-select.
type TrackProbeOptions struct {
	Preference   TrackPreference
	Linker       debrid.CachedFileLinker
	ProviderID   string
	Cache        TrackProbeCache
	TopN         int
	Budget       time.Duration
	PerCandidate time.Duration
	Pace         time.Duration
	// Stagger is how long a candidate runs alone before the next one
	// starts next to it; Parallel caps how many run at once (0 = defaults).
	Stagger  time.Duration
	Parallel int
	// ExtraCandidates and ExtraBudget extend the search while nothing has
	// the first preferred language (0 = defaults; ExtraCandidates < 0
	// turns the extension off).
	ExtraCandidates int
	ExtraBudget     time.Duration
	// WaitForLanguage picks an uncached release that has a better
	// language than every cached one (the profile's "wait for the
	// release with my language"); otherwise the best cached one starts.
	WaitForLanguage bool
	// Probe reads the tracks of a link (default: the track probe's ProbeURL).
	Probe func(ctx context.Context, link string) (*Tracks, error)
	// OnProgress also receives the progress text (e.g. for the TV's
	// loading screen); it must route to the requesting client only.
	OnProgress func(detail string)

	// Garceslab Anime (#100, plan §6): the requesting device. Fit says how a probed file plays
	// on it (the playback decision with quality "original"); nil: no device ranking. The
	// candidates are ranked, never dropped: the ones that play here without a conversion first,
	// by subtitles, then the ones that need one.
	Fit func(*Tracks) PlaybackFit
	// DrawsImageSubtitles: the device draws image subtitles (PGS) itself (a browser); the TV
	// doesn't, so for it an image track only counts once OCR made it text.
	DrawsImageSubtitles bool
	// Translatable are the subtitle languages translation turns into the preferred one
	// (canonical keys; nil: English and French).
	Translatable []string
}

// PlaybackFit is how a file plays on the requesting device.
type PlaybackFit string

const (
	// FitUnknown: the file's tracks weren't read (or its video wasn't recorded).
	FitUnknown PlaybackFit = ""
	// FitDirect: the device plays the file as it is.
	FitDirect PlaybackFit = "direct"
	// FitRepackaged: the server repackages it or converts only its audio (CPU, cheap).
	FitRepackaged PlaybackFit = "repackaged"
	// FitConverted: the server converts its video (a GPU conversion slot).
	FitConverted PlaybackFit = "converted"
)
