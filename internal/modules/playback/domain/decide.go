package domain

import (
	"errors"
	"slices"
)

// The decision ladder (plan #100, §3.4): for a file, a device and the person's choices, the
// cheapest way that plays. Rungs are tried in order and the first that applies wins:
//
//	direct  the device plays the file as it is (no server work)
//	remux   the video and audio play, the file format doesn't: copied into HLS segments (CPU)
//	audio   the video plays, the chosen audio doesn't: video copied, audio converted to AAC (CPU)
//	auto    Auto was chosen and the connection carries the original: the video copied into HLS
//	        segments as remux or audio would (CPU), so a stall can still step down to a tier
//	full    the video doesn't play, a lower quality or Auto was chosen (and the original doesn't
//	        fit or stalled), or the video can't be copied (no usable seek index): converted to
//	        H.264 8-bit, per quality tier (GPU)
//
// The decision is pure: whether the server has a free conversion slot, is too hot or has a GPU
// is checked by the use case, which may step down to a copy path (§4.4). Subtitles never change
// the path: every device draws text and ASS, the browser draws image subtitles, and the TV gets
// them as recognised text (§5).

// Path is how a stream is played.
type Path string

const (
	PathDirect Path = "direct"
	PathRemux  Path = "remux"
	PathAudio  Path = "audio"
	PathFull   Path = "full"
)

// NeedsConversion reports whether the path converts the video (needs a conversion slot and the
// GPU). Auto-select ranks direct, remux and audio together as "plays here cheaply" and the
// releases that need a conversion after them (plan §6); the use case steps down from a
// conversion only to a path that doesn't need one (§3.4, §4.4).
func (p Path) NeedsConversion() bool { return p == PathFull }

// StreamAction is what the server does with a stream.
type StreamAction string

const (
	ActionCopy   StreamAction = "copy"   // unchanged (played as it is, or copied into segments)
	ActionEncode StreamAction = "encode" // converted
	ActionNone   StreamAction = "none"   // there is no such stream (a file without audio)
)

// Request is what the person chose.
type Request struct {
	// AudioTrack is the chosen audio track's number; 0 means the file's default.
	AudioTrack int64
	// SubtitleTrack is the chosen subtitle track's number; 0 means none.
	SubtitleTrack int64
	// Quality is the chosen quality; "" means original (the use case maps a missing quality
	// to its default, home or away, before asking).
	Quality Quality
	// OriginalStalled is true once Auto played the original and it stalled on this device (the
	// player says so): Auto then converts, starting on a tier below the original's bitrate.
	OriginalStalled bool
}

// Decision is how the stream plays.
type Decision struct {
	Path Path
	// Quality is the quality that plays: original, a tier, or auto.
	Quality Quality
	// Qualities is the player's quality menu for this file on this device.
	Qualities []Quality
	Video     VideoPlan
	Audio     AudioPlan
	// Reasons say why, in plain words; the first is the main one.
	Reasons []string
	// SourceBitrateKbps is the file's average bitrate, shown next to "Original".
	SourceBitrateKbps int
}

// VideoPlan is what happens to the video.
type VideoPlan struct {
	Action StreamAction
	// Codec is the codec the device receives.
	Codec VideoCodec
	// Tiers are the encoded outputs, best first (only when Action is encode).
	Tiers []Tier
	// StartTier is the tier "Auto" starts on.
	StartTier Quality
}

// AudioPlan is what happens to the chosen audio track.
type AudioPlan struct {
	Action StreamAction
	Track  int64
	// Codec and Channels are what the device receives.
	Codec    AudioCodec
	Channels int
	// BitrateKbps is the encoded bitrate (only when Action is encode).
	BitrateKbps int
	// Chosen: the viewer picked this track (the request named it); otherwise it is the file's
	// default. A picked track is the only one a player may select by itself (#376 review).
	Chosen bool
}

var (
	// ErrNoVideo is returned for a file without a video track.
	ErrNoVideo = errors.New("the file has no video track")
	// ErrUnknownQuality is returned for a quality the menu doesn't have.
	ErrUnknownQuality = errors.New("unknown quality")
	// ErrUnknownAudioTrack is returned when the chosen audio track isn't in the file.
	ErrUnknownAudioTrack = errors.New("the chosen audio track is not in the file")
	// ErrUnknownSubtitleTrack is returned when the chosen subtitle track isn't in the file.
	ErrUnknownSubtitleTrack = errors.New("the chosen subtitle track is not in the file")
	// ErrNoPlayablePath is returned when no rung applies: the device plays neither the file nor
	// the server's HLS streams.
	ErrNoPlayablePath = errors.New("this device can play neither the file nor the server's converted stream")
)

// Rung is one step of the ladder: it returns the decision and true when it applies. It gets a
// checked request (the audio track resolved, the quality one the file offers on this device).
type Rung func(src Source, p ClientProfile, req Request) (Decision, bool)

// Ladder is an ordered list of rungs, cheapest first.
type Ladder []Rung

// DefaultLadder is direct → remux → audio → auto (copied) → full.
func DefaultLadder() Ladder {
	return Ladder{DirectRung, RemuxRung, AudioRung, AutoCopyRung, FullRung}
}

// CopyLadder is the ladder without direct play (the device can't play the file directly right
// now, or the stream already is a playback session): remux → audio → auto (copied) → full.
func CopyLadder() Ladder {
	return Ladder{RemuxRung, AudioRung, AutoCopyRung, FullRung}
}

// DecidePath decides how a file plays on a device with the default ladder.
func DecidePath(src Source, p ClientProfile, req Request) (Decision, error) {
	return DefaultLadder().Decide(src, p, req)
}

// Decide checks the request, then returns the first rung's decision that applies, with the
// quality menu, the source's bitrate and the notes about the request added.
func (l Ladder) Decide(src Source, p ClientProfile, req Request) (Decision, error) {
	if src.Video == nil {
		return Decision{}, ErrNoVideo
	}
	chosen := req.AudioTrack != 0
	req, notes, err := checkRequest(src, p, req)
	if err != nil {
		return Decision{}, err
	}
	for _, rung := range l {
		d, ok := rung(src, p, req)
		if !ok {
			continue
		}
		d.Audio.Chosen = chosen && d.Audio.Track == req.AudioTrack
		d.Reasons = append(d.Reasons, notes...)
		d.Qualities = OfferedQualities(src, p)
		d.SourceBitrateKbps = src.BitrateKbps
		return d, nil
	}
	return Decision{}, ErrNoPlayablePath
}

// OfferedQualities is the quality menu: Original, the lower qualities the file and the device
// allow, and Auto when there is at least one.
func OfferedQualities(src Source, p ClientProfile) []Quality {
	out := []Quality{QualityOriginal}
	if !canConvertFor(p) {
		return out
	}
	tiers := OfferedTiers(src.Video, p)
	for _, t := range tiers {
		out = append(out, t.Quality)
	}
	if len(tiers) > 0 {
		out = append(out, QualityAuto)
	}
	return out
}

// checkRequest resolves the default audio track, checks the tracks exist, and maps a quality
// the file doesn't offer on this device to the closest one it does, with a note saying so.
func checkRequest(src Source, p ClientProfile, req Request) (Request, []string, error) {
	var notes []string
	if req.Quality == "" {
		req.Quality = QualityOriginal
	}
	if !knownQuality(req.Quality) {
		return req, nil, ErrUnknownQuality
	}
	if req.AudioTrack == 0 {
		if a, ok := src.DefaultAudio(); ok {
			req.AudioTrack = a.Track
		}
	} else if _, ok := src.AudioTrack(req.AudioTrack); !ok {
		return req, nil, ErrUnknownAudioTrack
	}
	if req.SubtitleTrack != 0 {
		st, ok := src.SubtitleTrack(req.SubtitleTrack)
		if !ok {
			return req, nil, ErrUnknownSubtitleTrack
		}
		if st.Kind == SubtitleImage && !p.DrawsSubtitles(SubtitleImage) {
			notes = append(notes, reasonImageSubtitles())
		}
	}

	if req.Quality == QualityOriginal {
		return req, notes, nil
	}
	canConvert := canConvertFor(p)
	var tiers []Tier
	if canConvert {
		tiers = OfferedTiers(src.Video, p)
	}
	if len(tiers) == 0 {
		notes = append([]string{reasonNoTiers(canConvert)}, notes...)
		req.Quality = QualityOriginal
		return req, notes, nil
	}
	if req.Quality == QualityAuto || slices.ContainsFunc(tiers, func(t Tier) bool { return t.Quality == req.Quality }) {
		return req, notes, nil
	}
	// A tier above what the file or the device offers: the best one offered below it.
	asked := tierHeight(req.Quality)
	got := tiers[len(tiers)-1]
	for _, t := range tiers {
		if t.Height <= asked {
			got = t
			break
		}
	}
	byDevice := p.MaxHeight > 0 && asked > p.MaxHeight
	notes = append([]string{reasonTierNotOffered(req.Quality, got.Quality, byDevice)}, notes...)
	req.Quality = got.Quality
	return req, notes, nil
}

func tierHeight(q Quality) int {
	for _, t := range standardTiers() {
		if t.Quality == q {
			return t.Height
		}
	}
	return 0
}

// canConvertFor reports whether the device plays what the server's conversion produces: HLS
// with H.264 High 8-bit video and AAC audio.
func canConvertFor(p ClientProfile) bool {
	_, aac := p.AudioChannels(AudioAAC)
	return p.PlaysHLS() && aac && p.PlaysVideo(VideoH264, ProfileH264High, 8)
}

// videoCodecPlayable reports whether the device decodes the video's codec, profile and depth.
// On a server preset (the TV), H.264 whose profile couldn't be read and that isn't known to be
// over 8-bit counts as High 8-bit: the TV converts only by exception, and almost every such
// file is ordinary 8-bit H.264.
func videoCodecPlayable(v *VideoStream, p ClientProfile) bool {
	if p.Preset == PresetLGWebOS && v.Codec == VideoH264 && v.Profile == ProfileUnknown && v.BitDepth <= 8 {
		return p.PlaysVideo(VideoH264, ProfileH264High, 8)
	}
	return p.PlaysVideo(v.Codec, v.Profile, v.BitDepth)
}

// tsCopyable reports whether the video can be copied into the server's MPEG-TS HLS segments
// and still play on the device: H.264 always; HEVC only where the profile says the device plays
// it from MPEG-TS (the TV); AV1, VP9 and VP8 never (MPEG-TS can't carry them for any player).
func tsCopyable(v *VideoStream, p ClientProfile) bool {
	switch v.Codec {
	case VideoH264:
		return true
	case VideoHEVC:
		return p.CopiesHEVCInTS
	}
	return false
}

// videoTooTall reports whether the video is taller than the device shows.
func videoTooTall(v *VideoStream, p ClientProfile) bool {
	return p.MaxHeight > 0 && v.Height > p.MaxHeight
}

func videoPlayable(v *VideoStream, p ClientProfile) bool {
	return videoCodecPlayable(v, p) && !videoTooTall(v, p)
}

// hlsCopyable reports whether an audio track can be copied into the server's MPEG-TS segments
// and played there by the device: AAC, MP3, AC-3 and E-AC-3 can; Opus, FLAC, DTS and TrueHD
// can't be carried in them for every player, so they are converted.
func hlsCopyable(a AudioStream, p ClientProfile) bool {
	switch a.Codec {
	case AudioAAC, AudioMP3, AudioAC3, AudioEAC3:
		return p.PlaysAudio(a.Codec, a.Channels)
	}
	return false
}

// firstPlayableAudio is the track a device that can't choose plays: the first it decodes.
func firstPlayableAudio(src Source, p ClientProfile) int64 {
	for _, a := range src.Audio {
		if p.PlaysAudio(a.Codec, a.Channels) {
			return a.Track
		}
	}
	return 0
}

func copyVideo(v *VideoStream) VideoPlan {
	return VideoPlan{Action: ActionCopy, Codec: v.Codec}
}

func copyAudio(src Source, track int64) AudioPlan {
	a, ok := src.AudioTrack(track)
	if !ok {
		return AudioPlan{Action: ActionNone}
	}
	return AudioPlan{Action: ActionCopy, Track: a.Track, Codec: a.Codec, Channels: a.Channels}
}

// encodeAudio converts to AAC: 5.1 at 384 kbps when the track has more than two channels and
// the device plays 5.1 AAC, else stereo at 128 kbps (as the transcoder's DecideAudioTranscode).
func encodeAudio(a AudioStream, p ClientProfile) (AudioPlan, bool) {
	maxCh, ok := p.AudioChannels(AudioAAC)
	if !ok {
		return AudioPlan{}, false
	}
	if a.Channels > 2 && maxCh >= 6 {
		return AudioPlan{Action: ActionEncode, Track: a.Track, Codec: AudioAAC, Channels: 6, BitrateKbps: 384}, true
	}
	return AudioPlan{Action: ActionEncode, Track: a.Track, Codec: AudioAAC, Channels: 2, BitrateKbps: 128}, true
}

// DirectRung: quality original, and the device plays the file, its video and the chosen audio
// track as they are (and can pick that track, or it is the one it plays by itself).
func DirectRung(src Source, p ClientProfile, req Request) (Decision, bool) {
	if req.Quality != QualityOriginal || !p.PlaysContainer(src.Container) || !videoPlayable(src.Video, p) {
		return Decision{}, false
	}
	if a, ok := src.AudioTrack(req.AudioTrack); ok {
		if !p.PlaysAudio(a.Codec, a.Channels) {
			return Decision{}, false
		}
		if !p.SelectsAudioTrack && firstPlayableAudio(src, p) != a.Track {
			return Decision{}, false
		}
	}
	return Decision{
		Path:    PathDirect,
		Quality: QualityOriginal,
		Video:   copyVideo(src.Video),
		Audio:   copyAudio(src, req.AudioTrack),
		Reasons: []string{reasonDirect()},
	}, true
}

// copyPathPossible: quality original, the device plays HLS and the video, the video can be
// carried in the server's MPEG-TS segments, and the Cues let the server cut it on keyframes.
func copyPathPossible(src Source, p ClientProfile, req Request) bool {
	return req.Quality == QualityOriginal && p.PlaysHLS() && src.Seek.VideoKeyframes &&
		videoPlayable(src.Video, p) && tsCopyable(src.Video, p)
}

// RemuxRung: the video and the chosen audio play and can be copied into HLS segments; the file
// format doesn't play, or the device can't pick the chosen audio track in the file.
func RemuxRung(src Source, p ClientProfile, req Request) (Decision, bool) {
	if !copyPathPossible(src, p, req) {
		return Decision{}, false
	}
	a, hasAudio := src.AudioTrack(req.AudioTrack)
	if hasAudio && !hlsCopyable(a, p) {
		return Decision{}, false
	}
	reason := reasonRemux()
	switch {
	case !p.PlaysContainer(src.Container):
		reason = reasonRemuxContainer(src.Container)
	case hasAudio && !p.SelectsAudioTrack && firstPlayableAudio(src, p) != a.Track:
		reason = reasonRemuxAudioTrack()
	}
	return Decision{
		Path:    PathRemux,
		Quality: QualityOriginal,
		Video:   copyVideo(src.Video),
		Audio:   copyAudio(src, req.AudioTrack),
		Reasons: []string{reason},
	}, true
}

// AudioRung: the video plays and can be copied; the chosen audio can't be played or copied,
// so it is converted to AAC.
func AudioRung(src Source, p ClientProfile, req Request) (Decision, bool) {
	if !copyPathPossible(src, p, req) {
		return Decision{}, false
	}
	a, ok := src.AudioTrack(req.AudioTrack)
	if !ok || hlsCopyable(a, p) {
		return Decision{}, false
	}
	plan, ok := encodeAudio(a, p)
	if !ok {
		return Decision{}, false
	}
	return Decision{
		Path:    PathAudio,
		Quality: QualityOriginal,
		Video:   copyVideo(src.Video),
		Audio:   plan,
		Reasons: []string{reasonAudio(a, p)},
	}, true
}

// autoMarginNum/autoMarginDen is how much faster than the original's bitrate the connection must be for Auto to
// play the original: 1.5 (a 50% margin), as the measured speed varies and the bitrate peaks.
const (
	autoMarginNum = 3
	autoMarginDen = 2
)

// AutoFitsOriginal reports whether Auto may play the original: known is false when the device's
// bandwidth or the file's bitrate isn't known (it can't be checked), and then fits is true: the
// original is tried first and the player steps down to a converted tier if it stalls (the GPU
// is used only when needed). When both are known, it fits with the margin or it doesn't.
func AutoFitsOriginal(src Source, p ClientProfile) (fits, known bool) {
	if p.BandwidthKbps <= 0 || src.BitrateKbps <= 0 {
		return true, false
	}
	return p.BandwidthKbps*autoMarginDen >= src.BitrateKbps*autoMarginNum, true
}

// AutoCopyRung: Auto was chosen, the original hasn't stalled, the connection carries it (or its
// speed can't be checked yet) and the video and audio can be copied into HLS segments (the remux
// or audio rung applies to the original): the video is copied, no GPU. It is always a playback
// session, never direct play, so the quality menu stays and a stall can step down to a converted
// tier (plan §4.4).
func AutoCopyRung(src Source, p ClientProfile, req Request) (Decision, bool) {
	if req.Quality != QualityAuto || req.OriginalStalled {
		return Decision{}, false
	}
	fits, known := AutoFitsOriginal(src, p)
	if !fits {
		return Decision{}, false
	}
	o := req
	o.Quality = QualityOriginal
	var d Decision
	ok := false
	for _, rung := range []Rung{RemuxRung, AudioRung} {
		if d, ok = rung(src, p, o); ok {
			break
		}
	}
	if !ok {
		return Decision{}, false
	}
	reasons := []string{reasonAutoOriginal(known)}
	for _, r := range d.Reasons {
		if r != reasonRemux() {
			reasons = append(reasons, r)
		}
	}
	d.Quality = QualityAuto
	d.Reasons = reasons
	return d, true
}

// FullRung converts the video to H.264 8-bit: at the source's size (shrunk to what the device
// shows) for quality original, at the chosen tier, or at every offered tier for Auto. The audio
// is copied when it can be, else converted to AAC.
func FullRung(src Source, p ClientProfile, req Request) (Decision, bool) {
	if !canConvertFor(p) {
		return Decision{}, false
	}
	v := src.Video
	d := Decision{Path: PathFull, Quality: req.Quality, Audio: AudioPlan{Action: ActionNone}}
	video := VideoPlan{Action: ActionEncode, Codec: VideoH264}

	switch req.Quality {
	case QualityOriginal:
		tier := originalSizeTier(v, p)
		video.Tiers = []Tier{tier}
		switch {
		case !videoCodecPlayable(v, p) && v.Profile == ProfileUnknown && v.Codec != VideoOther:
			d.Reasons = append(d.Reasons, reasonVideoUnreadable())
		case !videoCodecPlayable(v, p):
			d.Reasons = append(d.Reasons, reasonVideoUnplayable(v))
		}
		if videoTooTall(v, p) {
			d.Reasons = append(d.Reasons, reasonVideoTooTall(v, tier.Height))
		}
		if len(d.Reasons) == 0 && !tsCopyable(v, p) {
			d.Reasons = append(d.Reasons, reasonVideoNotCopyable(v))
		}
		if len(d.Reasons) == 0 && !src.Seek.VideoKeyframes {
			d.Reasons = append(d.Reasons, reasonNoSeekIndex())
		}
		if len(d.Reasons) == 0 {
			d.Reasons = append(d.Reasons, reasonConvert())
		}
	case QualityAuto:
		video.Tiers = OfferedTiers(v, p)
		if req.OriginalStalled {
			d.Reasons = append(d.Reasons, reasonAutoStalled())
		} else {
			d.Reasons = append(d.Reasons, reasonQualityChosen(QualityAuto))
		}
	default:
		for _, t := range OfferedTiers(v, p) {
			if t.Quality == req.Quality {
				video.Tiers = []Tier{t}
			}
		}
		d.Reasons = append(d.Reasons, reasonQualityChosen(req.Quality))
	}
	if len(video.Tiers) == 0 {
		return Decision{}, false
	}

	if a, ok := src.AudioTrack(req.AudioTrack); ok {
		if hlsCopyable(a, p) {
			d.Audio = copyAudio(src, a.Track)
		} else {
			plan, ok := encodeAudio(a, p)
			if !ok {
				return Decision{}, false
			}
			d.Audio = plan
			d.Reasons = append(d.Reasons, reasonAudio(a, p))
		}
	}
	if req.Quality == QualityAuto {
		video.StartTier = startTier(video.Tiers, autoBandwidth(src, p, req), audioKbps(d.Audio))
	}
	d.Video = video
	return d, true
}

// autoBandwidth is the bandwidth Auto's first tier is chosen by: the device's measured one, but
// once the original stalled, no more than the original's bitrate (it didn't fit, whatever the
// last measurement said).
func autoBandwidth(src Source, p ClientProfile, req Request) int {
	bw := p.BandwidthKbps
	if req.OriginalStalled && src.BitrateKbps > 0 && (bw <= 0 || bw > src.BitrateKbps) {
		bw = src.BitrateKbps
	}
	return bw
}

// audioKbps estimates the audio's share of the bandwidth for choosing Auto's first tier: the
// encoded bitrate, or a typical one for a copied track.
func audioKbps(a AudioPlan) int {
	switch a.Action {
	case ActionEncode:
		return a.BitrateKbps
	case ActionCopy:
		if a.Channels > 2 {
			return 640
		}
		return 192
	}
	return 0
}
