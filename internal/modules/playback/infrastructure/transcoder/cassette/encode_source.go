package cassette

import (
	"context"
	"errors"
	"fmt"

	"seanime/internal/modules/playback/domain"
)

// ErrUnknownDuration is returned by EncodeSource for a file whose length the header doesn't give
// (written to a pipe): its fixed segments can't be listed.
var ErrUnknownDuration = errors.New("cassette: the file's length is unknown, so its segments can't be listed")

// ErrNotAConvertedPath is returned by EncodeSource for a decision that doesn't convert the video.
var ErrNotAConvertedPath = errors.New("cassette: the decision doesn't convert the video")

// EncodeSource builds the cassette source of a converted ("full") decision: key is the playback
// session's converter key, input the loopback URL of its file. Its segments are fixed
// SegmentSeconds ones (no index of the source is needed), its tiers the decision's, fitted to the
// source's shape. beforeProcess runs before each of its ffmpeg (the budget's memory check).
func EncodeSource(key SessionKey, input string, src domain.Source, d domain.Decision, enc VideoEncoder, beforeProcess func(context.Context) error) (Source, error) {
	if d.Path != domain.PathFull || d.Video.Action != domain.ActionEncode || len(d.Video.Tiers) == 0 {
		return Source{}, ErrNotAConvertedPath
	}
	if !safeKey(key) {
		return Source{}, ErrBadSessionKey
	}
	if src.Video == nil {
		return Source{}, domain.ErrNoVideo
	}
	if src.Duration <= 0 {
		return Source{}, ErrUnknownDuration
	}
	if enc == nil {
		return Source{}, errors.New("cassette: no video encoder")
	}
	in := EncodeInput{Codec: string(src.Video.Codec), BitDepth: src.Video.BitDepth, Width: src.Video.Width, Height: src.Video.Height}
	plan := &EncodePlan{Encoder: enc, Input: in, Audio: map[int32]AudioTranscodeDecision{}, BeforeProcess: beforeProcess}
	for _, t := range d.Video.Tiers {
		w, h := FitTier(in, t.Width, t.Height)
		plan.Tiers = append(plan.Tiers, EncodeTier{Quality: Quality(t.Quality), Width: w, Height: h, VideoKbps: t.VideoKbps, MaxKbps: t.MaxKbps})
	}
	if d.Audio.Action == domain.ActionCopy || d.Audio.Action == domain.ActionEncode {
		idx, ok := AudioIndexOf(src, d.Audio.Track)
		if !ok {
			return Source{}, fmt.Errorf("%w: audio track %d", domain.ErrUnknownAudioTrack, d.Audio.Track)
		}
		plan.Audio[idx] = audioDecision(d.Audio)
	}
	info := MediaInfoFromSource(src)
	for idx := range plan.Audio {
		PreferAudio(info, idx, d.Audio.Chosen) // the one planned audio
	}
	return Source{
		Key:       key,
		Input:     input,
		Hash:      string(key),
		MediaInfo: info,
		Remote:    true,
		Keyframes: FixedKeyframes(src.Duration.Seconds()),
		Encode:    plan,
	}, nil
}
