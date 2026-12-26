package domain

import (
	"slices"
	"sort"
	"time"
)

// The source description (plan #100, §3.2): what a release's file holds, as the playback decision
// needs it. It is built from the Matroska header the server already reads for direct play
// (tracks, CodecPrivate, Cues), never from ffprobe over the network: a debrid file is read with
// a few ranged requests, not downloaded.

// MaxCopyKeyframeGap is the longest gap between two indexed video keyframes for which the video
// can still be copied into HLS segments: a copied segment starts on a keyframe, so a longer gap
// means segments that long, and seeking that coarse. The plan says 10 s; it is 15 s because
// x264's and x265's default keyframe interval (250 frames) is 10.4 s at 23.976 fps, so one still
// scene would otherwise turn every copy path into a GPU conversion. HLS segments that long still
// play.
const MaxCopyKeyframeGap = 15 * time.Second

// SourceHeader is the raw input: the parts of the file's header the description reads. The
// Matroska parser's adapter fills it (infrastructure/matroska); it is plain data so the
// description stays pure and testable without files.
type SourceHeader struct {
	Container Container
	// Duration is the file's duration from its header; 0 when unknown.
	Duration time.Duration
	// SizeBytes is the file's size; 0 when unknown.
	SizeBytes int64
	Tracks    []HeaderTrack
	// Cues is the file's seek index, one entry per indexed track position.
	Cues []HeaderCue
}

// HeaderTrackType is a track's type in the header.
type HeaderTrackType string

const (
	HeaderTrackVideo    HeaderTrackType = "video"
	HeaderTrackAudio    HeaderTrackType = "audio"
	HeaderTrackSubtitle HeaderTrackType = "subtitle"
	HeaderTrackOther    HeaderTrackType = "other"
)

// HeaderTrack is one track entry of the header.
type HeaderTrack struct {
	Number       int64
	Type         HeaderTrackType
	CodecID      string // Matroska CodecID (V_MPEG4/ISO/AVC, A_AAC, S_TEXT/ASS, …)
	CodecPrivate []byte
	Name         string
	Language     string
	Default      bool
	Forced       bool
	// Video
	Width, Height int
	// DefaultDuration is the duration of one frame; 0 when the header doesn't say.
	DefaultDuration time.Duration
	// Audio
	Channels int
}

// HeaderCue is one seek index entry: a time and the track it indexes (0: not said; such a cue is
// taken as the video's, which is what muxers index).
type HeaderCue struct {
	Time  time.Duration
	Track int64
}

// Source is the description of a file the playback decision reads.
type Source struct {
	Container Container
	// Video is the first video track; nil when the file has none.
	Video     *VideoStream
	Audio     []AudioStream
	Subtitles []SubtitleStream
	Duration  time.Duration
	SizeBytes int64
	// BitrateKbps is the whole file's average bitrate (size ÷ duration): whether "Original"
	// fits the connection. 0 when the size or the duration is unknown.
	BitrateKbps int
	Seek        SeekIndex
}

// VideoStream describes the video track.
type VideoStream struct {
	Track   int64
	Codec   VideoCodec
	Profile VideoProfile
	// BitDepth is 8, 10 or 12; 0 when CodecPrivate couldn't be read.
	BitDepth      int
	Width, Height int
	// FrameRate in frames per second; 0 when the header doesn't say.
	FrameRate float64
	// CodecString is the RFC 6381 codec string ("avc1.640028"); "" when unknown.
	CodecString string
}

// AudioStream describes an audio track.
type AudioStream struct {
	Track    int64
	Codec    AudioCodec
	Channels int
	Language string
	Name     string
	Default  bool
}

// SubtitleStream describes a subtitle track.
type SubtitleStream struct {
	Track    int64
	Kind     SubtitleKind
	CodecID  string
	Language string
	Name     string
	Default  bool
	Forced   bool
}

// SeekIndex says what the file's Cues index.
type SeekIndex struct {
	// VideoKeyframes is true when the Cues index the video densely enough to copy it into HLS
	// segments: from the start to the end with no gap over MaxCopyKeyframeGap.
	VideoKeyframes bool
	// VideoCues is how many cues index the video.
	VideoCues int
	// LongestVideoGap is the longest gap between two video cues (including from the start and
	// to the end when the duration is known).
	LongestVideoGap time.Duration
	// VideoCueTimes are the indexed video keyframes, in order and without repeats: where copied
	// HLS segments start.
	VideoCueTimes []time.Duration
	// SubtitleTracks lists the subtitle tracks the Cues index (recent mkvmerge versions write
	// cues for them): their image subtitles can be read with ranged requests (plan §5.3).
	SubtitleTracks []int64
}

// DescribeSource builds the description of a file from its header.
func DescribeSource(h SourceHeader) Source {
	s := Source{
		Container: h.Container,
		Duration:  h.Duration,
		SizeBytes: h.SizeBytes,
	}
	if h.SizeBytes > 0 && h.Duration > 0 {
		s.BitrateKbps = int(float64(h.SizeBytes) * 8 / h.Duration.Seconds() / 1000)
	}
	for _, t := range h.Tracks {
		switch t.Type {
		case HeaderTrackVideo:
			if s.Video == nil {
				s.Video = describeVideo(t)
			}
		case HeaderTrackAudio:
			s.Audio = append(s.Audio, AudioStream{
				Track:    t.Number,
				Codec:    AudioCodecFromMatroska(t.CodecID),
				Channels: t.Channels,
				Language: t.Language,
				Name:     t.Name,
				Default:  t.Default,
			})
		case HeaderTrackSubtitle:
			s.Subtitles = append(s.Subtitles, SubtitleStream{
				Track:    t.Number,
				Kind:     SubtitleKindFromMatroska(t.CodecID),
				CodecID:  t.CodecID,
				Language: t.Language,
				Name:     t.Name,
				Default:  t.Default,
				Forced:   t.Forced,
			})
		}
	}
	s.Seek = describeSeekIndex(h, s)
	return s
}

func describeVideo(t HeaderTrack) *VideoStream {
	v := &VideoStream{
		Track:  t.Number,
		Codec:  VideoCodecFromMatroska(t.CodecID),
		Width:  t.Width,
		Height: t.Height,
	}
	v.CodecString = CodecString(v.Codec, t.CodecPrivate)
	if f, err := ParseCodecPrivate(v.Codec, t.CodecPrivate); err == nil {
		v.Profile = f.Profile
		v.BitDepth = f.BitDepth
	}
	if t.DefaultDuration > 0 {
		v.FrameRate = float64(time.Second) / float64(t.DefaultDuration)
	}
	return v
}

func describeSeekIndex(h SourceHeader, s Source) SeekIndex {
	var idx SeekIndex
	subtitle := map[int64]bool{}
	for _, st := range s.Subtitles {
		subtitle[st.Track] = true
	}
	indexedSubs := map[int64]bool{}
	var videoTimes []time.Duration
	for _, c := range h.Cues {
		switch {
		case s.Video != nil && (c.Track == s.Video.Track || c.Track == 0):
			videoTimes = append(videoTimes, c.Time)
		case subtitle[c.Track]:
			indexedSubs[c.Track] = true
		}
	}
	for _, st := range s.Subtitles {
		if indexedSubs[st.Track] {
			idx.SubtitleTracks = append(idx.SubtitleTracks, st.Track)
		}
	}

	if len(videoTimes) == 0 {
		return idx
	}
	sort.Slice(videoTimes, func(i, j int) bool { return videoTimes[i] < videoTimes[j] })
	videoTimes = slices.Compact(videoTimes)
	idx.VideoCues = len(videoTimes)
	idx.VideoCueTimes = videoTimes
	gap := videoTimes[0] // from the start
	for i := 1; i < len(videoTimes); i++ {
		gap = max(gap, videoTimes[i]-videoTimes[i-1])
	}
	if h.Duration > 0 {
		gap = max(gap, h.Duration-videoTimes[len(videoTimes)-1])
	}
	idx.LongestVideoGap = gap
	idx.VideoKeyframes = gap <= MaxCopyKeyframeGap
	return idx
}

// AudioTrack returns the audio track with this number.
func (s Source) AudioTrack(track int64) (AudioStream, bool) {
	for _, a := range s.Audio {
		if a.Track == track {
			return a, true
		}
	}
	return AudioStream{}, false
}

// SubtitleTrack returns the subtitle track with this number.
func (s Source) SubtitleTrack(track int64) (SubtitleStream, bool) {
	for _, st := range s.Subtitles {
		if st.Track == track {
			return st, true
		}
	}
	return SubtitleStream{}, false
}

// DefaultAudio returns the audio track a player starts with: the first marked default, else the
// first one.
func (s Source) DefaultAudio() (AudioStream, bool) {
	for _, a := range s.Audio {
		if a.Default {
			return a, true
		}
	}
	if len(s.Audio) > 0 {
		return s.Audio[0], true
	}
	return AudioStream{}, false
}
