package debridstream

// Garceslab Anime (#100, plan §6): the auto-select ranks the releases by how they play on the
// device that starts the stream. The track probe reads a few candidates' headers; for each, the
// same decision ladder as the start (with quality "original") says whether the device plays it as
// it is, the server only repackages it (or converts its audio), or it needs its video converted.
// The releases module only sees that answer (releases.PlaybackFit).

import (
	"context"
	"time"

	"seanime/internal/modules/playback/domain"
	releases "seanime/internal/modules/releases/contracts"
)

type deviceProfileKey struct{}

// withDeviceProfile carries the starting device's capability profile to the auto-select (nil: a
// start without one, an old client or the TV, ranked with the TV preset as today).
func withDeviceProfile(ctx context.Context, p *domain.ClientProfile) context.Context {
	if p == nil {
		return ctx
	}
	return context.WithValue(ctx, deviceProfileKey{}, *p)
}

// deviceProfileFrom is the profile the ranking uses: the start's (resolved as the start's decision
// resolves it), else the TV preset.
func deviceProfileFrom(ctx context.Context) domain.ClientProfile {
	if sent, ok := ctx.Value(deviceProfileKey{}).(domain.ClientProfile); ok {
		if p, err := domain.ResolveClientProfile(sent); err == nil {
			return p
		}
	}
	return domain.LGWebOSProfile("")
}

// assumedSeekIndex stands for the Cues the track probe doesn't read: the probe reads the header
// only (a few ranged requests), so a file is assumed seekable enough to be repackaged. A file
// without a usable index is found at the start, whose ladder then converts it.
func assumedSeekIndex() domain.SeekIndex {
	return domain.SeekIndex{VideoKeyframes: true, VideoCues: 1, LongestVideoGap: 2 * time.Second}
}

// sourceOfTracks describes a probed file for the decision.
func sourceOfTracks(tr *releases.Tracks) domain.Source {
	h := domain.SourceHeader{Container: domain.ContainerMatroska, Duration: time.Duration(tr.DurationMs) * time.Millisecond}
	if v := tr.Video; v != nil {
		h.Tracks = append(h.Tracks, domain.HeaderTrack{Number: 1, Type: domain.HeaderTrackVideo, CodecID: v.CodecID,
			CodecPrivate: v.CodecPrivate, Width: v.Width, Height: v.Height})
	}
	first := func(langs []string) string {
		if len(langs) > 0 {
			return langs[0]
		}
		return ""
	}
	for i, a := range tr.Audio {
		h.Tracks = append(h.Tracks, domain.HeaderTrack{Number: int64(a.Number), Type: domain.HeaderTrackAudio, CodecID: a.CodecID,
			Name: a.Name, Language: first(a.Languages), Channels: a.Channels, Default: i == 0})
	}
	for _, s := range tr.Subtitles {
		h.Tracks = append(h.Tracks, domain.HeaderTrack{Number: int64(s.Number), Type: domain.HeaderTrackSubtitle, CodecID: s.CodecID,
			Name: s.Name, Language: first(s.Languages), Forced: s.Forced})
	}
	src := domain.DescribeSource(h)
	src.Seek = assumedSeekIndex()
	return src
}

// playbackFit says how a probed file plays on the device: the start's own ladder with quality
// "original" (no conversion slot is asked for: this only ranks).
func playbackFit(p domain.ClientProfile) func(*releases.Tracks) releases.PlaybackFit {
	return func(tr *releases.Tracks) releases.PlaybackFit {
		if tr == nil || tr.NotMatroska || tr.VideoUnknown || tr.Video == nil {
			return releases.FitUnknown
		}
		d, err := domain.DefaultLadder().Decide(sourceOfTracks(tr), p, domain.Request{Quality: domain.QualityOriginal})
		if err != nil {
			return releases.FitUnknown
		}
		switch d.Path {
		case domain.PathDirect:
			return releases.FitDirect
		case domain.PathRemux, domain.PathAudio:
			return releases.FitRepackaged
		case domain.PathFull:
			return releases.FitConverted
		}
		return releases.FitUnknown
	}
}

// rankForDevice sets the probe options' device ranking from the start's device.
func rankForDevice(ctx context.Context, o *releases.TrackProbeOptions) {
	device := deviceProfileFrom(ctx)
	o.Fit = playbackFit(device)
	o.DrawsImageSubtitles = device.DrawsSubtitles(domain.SubtitleImage)
}
