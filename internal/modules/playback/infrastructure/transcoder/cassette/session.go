package cassette

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
	"sync"

	"github.com/rs/zerolog"
)

// Session represents a per-file transcode session
type Session struct {
	// ready is closed once the first keyframes are known or could not be read.
	ready chan struct{}
	// err is set if initialization fails (written before ready is closed).
	err error

	Path      string
	Out       string
	Keyframes *KeyframeIndex
	Info      *videofile.MediaInfo
	Ladder    []QualityLadderEntry

	// videos and audios are created lazily
	videosMu sync.Mutex
	videos   map[Quality]*Pipeline

	audiosMu sync.Mutex
	audios   map[int32]*Pipeline

	// destroyed is set by Destroy while holding videosMu and audiosMu (read under either): a
	// destroyed session creates no pipeline, so it starts no ffmpeg.
	destroyed bool

	// stopping counts the pipelines dropped from videos/audios whose ffmpeg is still being
	// stopped; stopped is closed when it is back to 0. A new pipeline writes to the same segment
	// files, so it reuses or encodes nothing until then (waitStops). stoppingMu is a leaf lock,
	// taken under videosMu or audiosMu.
	stoppingMu sync.Mutex
	stopping   int
	stopped    chan struct{}

	settings *Settings
	governor *Governor
	logger   *zerolog.Logger
}

// NewSession creates a transcode session and starts keyframe extraction
func NewSession(
	path, hash string,
	info *videofile.MediaInfo,
	settings *Settings,
	governor *Governor,
	keyframes *keyframeCache,
	logger *zerolog.Logger,
) *Session {
	s := &Session{
		ready:    make(chan struct{}),
		Path:     path,
		Out:      filepath.Join(settings.StreamDir, hash),
		videos:   make(map[Quality]*Pipeline),
		audios:   make(map[int32]*Pipeline),
		Info:     info,
		Ladder:   BuildQualityLadder(info),
		settings: settings,
		governor: governor,
		logger:   logger,
	}

	go func() {
		defer close(s.ready)
		duration := 0.0
		if info != nil {
			duration = float64(info.Duration)
		}
		s.Keyframes, s.err = keyframes.getOrExtractKeyframes(path, hash, duration, settings, logger)
	}()

	if len(s.Ladder) > 0 {
		logger.Debug().
			Int("tiers", len(s.Ladder)).
			Bool("canTransmux", s.Ladder[0].OriginalCanTransmux).
			Msg("cassette: quality ladder built")
	}

	return s
}

// WaitReady blocks until the keyframe index is ready, or until ctx is done (the request that
// waits went away: the extraction goes on for the next one).
func (s *Session) WaitReady(ctx context.Context) error {
	select {
	case <-s.ready:
	case <-ctx.Done():
		return fmt.Errorf("cassette: stopped waiting for the keyframes: %w", context.Cause(ctx))
	}
	if s.err != nil {
		return s.err
	}
	// The extraction failed after the first keyframes: the index stays incomplete, and an open
	// playlist that never grows would only make the player time out.
	return s.Keyframes.failure()
}

// master / index / segment accessors

// GetMaster returns the hls master playlist
func (s *Session) GetMaster(token string) string {
	return GenerateMasterPlaylist(s.Info, s.Ladder, token)
}

// GetVideoIndex returns the hls variant playlist for a quality
func (s *Session) GetVideoIndex(q Quality, token string) (string, error) {
	p, err := s.getVideoPipeline(q)
	if err != nil {
		return "", err
	}
	return p.GetIndex(token)
}

// GetVideoSegment returns the path to a video segment, blocking until ready
func (s *Session) GetVideoSegment(ctx context.Context, q Quality, seg int32) (string, error) {
	// The timeout is bounded by the pipeline constraints, but the request controls early cancellation.
	type result struct {
		path string
		err  error
	}
	ch := make(chan result, 1)

	go func() {
		p, err := s.getVideoPipeline(q)
		if err != nil {
			ch <- result{"", err}
			return
		}
		path, err := p.GetSegment(ctx, seg)
		ch <- result{path, err}
	}()

	select {
	case r := <-ch:
		return r.path, r.err
	case <-ctx.Done():
		return "", fmt.Errorf("cassette: context canceled waiting for video segment %d (%s)", seg, q)
	}
}

// GetAudioIndex returns the hls variant playlist for an audio track
func (s *Session) GetAudioIndex(audio int32, token string) (string, error) {
	p, err := s.getAudioPipeline(audio)
	if err != nil {
		return "", err
	}
	return p.GetIndex(token)
}

// GetAudioSegment returns the path to an audio segment
func (s *Session) GetAudioSegment(ctx context.Context, audio, seg int32) (string, error) {
	p, err := s.getAudioPipeline(audio)
	if err != nil {
		return "", err
	}
	return p.GetSegment(ctx, seg)
}

// video pipeline factory

func (s *Session) getVideoPipeline(q Quality) (*Pipeline, error) {
	s.videosMu.Lock()
	defer s.videosMu.Unlock()

	if s.destroyed {
		return nil, ErrDestroyed
	}
	if p, ok := s.videos[q]; ok {
		return p, nil
	}

	s.logger.Trace().Str("file", filepath.Base(s.Path)).Str("quality", string(q)).
		Msg("cassette: creating video pipeline")

	// Check if this quality can transmux.
	canTransmux := false
	if q == Original {
		for _, entry := range s.Ladder {
			if entry.Quality == Original {
				canTransmux = entry.OriginalCanTransmux
				break
			}
		}
	}

	buildArgs := func(segmentTimes string) []string {
		args := []string{"-map", "0:V:0"}

		if canTransmux {
			// no encode, just copy.
			args = append(args, "-c:v", "copy")
			return args
		}

		if q == Original {
			// Needs transcode even for original quality (e.g. HEVC).
			args = append(args, s.settings.HwAccel.EncodeFlags...)

			avgBitrate, maxBitrate := EffectiveBitrate(Original, s.Info.Video.Bitrate)
			if avgBitrate == 0 {
				avgBitrate = 5_000_000
				maxBitrate = 8_000_000
			}

			width := closestEven(int32(s.Info.Video.Width))
			args = append(args,
				"-vf", BuildVideoFilter(&s.settings.HwAccel, s.Info.Video, width, int32(s.Info.Video.Height)),
				"-bufsize", fmt.Sprint(maxBitrate*5),
				"-b:v", fmt.Sprint(avgBitrate),
				"-maxrate", fmt.Sprint(maxBitrate),
			)

			if s.settings.HwAccel.ForcedIDR {
				args = append(args, "-forced-idr", "1")
			}
			args = append(args,
				"-force_key_frames", segmentTimes,
				"-strict", "-2",
			)
			return args
		}

		// Downscale transcode.
		args = append(args, s.settings.HwAccel.EncodeFlags...)

		width := closestEven(int32(
			float64(q.Height()) / float64(s.Info.Video.Height) * float64(s.Info.Video.Width),
		))
		args = append(args,
			"-vf", BuildVideoFilter(&s.settings.HwAccel, s.Info.Video, width, int32(q.Height())),
			// "-vf", fmt.Sprintf(s.settings.HwAccel.ScaleFilter, width, q.Height()),
			"-bufsize", fmt.Sprint(q.MaxBitrate()*5),
			"-b:v", fmt.Sprint(q.AverageBitrate()),
			"-maxrate", fmt.Sprint(q.MaxBitrate()),
		)
		if s.settings.HwAccel.ForcedIDR {
			args = append(args, "-forced-idr", "1")
		}
		args = append(args,
			"-force_key_frames", segmentTimes,
			"-strict", "-2",
		)
		return args
	}

	outFmt := func(eid int) string {
		return filepath.Join(s.Out, fmt.Sprintf("segment-%s-%d-%%d.ts", q, eid))
	}

	label := fmt.Sprintf("video (%s)", q)
	if canTransmux {
		label = "video (original/transmux)"
	}

	p := NewPipeline(PipelineConfig{
		Kind:       VideoKind,
		Label:      label,
		Session:    s,
		Settings:   s.settings,
		Governor:   s.governor,
		Logger:     s.logger,
		BuildArgs:  buildArgs,
		OutPathFmt: outFmt,
	})
	s.videos[q] = p
	return p, nil
}

// audio pipeline factory

// getAudioPipeline creates or retrieves an audio pipeline.
func (s *Session) getAudioPipeline(idx int32) (*Pipeline, error) {
	s.audiosMu.Lock()
	defer s.audiosMu.Unlock()

	if s.destroyed {
		return nil, ErrDestroyed
	}
	if p, ok := s.audios[idx]; ok {
		return p, nil
	}

	s.logger.Trace().Str("file", filepath.Base(s.Path)).Int32("audio", idx).
		Msg("cassette: creating audio pipeline")

	// Get source audio info.
	var srcAudio *videofile.Audio
	for i := range s.Info.Audios {
		if int32(s.Info.Audios[i].Index) == idx {
			srcAudio = &s.Info.Audios[i]
			break
		}
	}

	decision := AudioTranscodeDecision{
		Codec:    "aac",
		Bitrate:  "128k",
		Channels: "2",
	}
	if srcAudio != nil {
		decision = DecideAudioTranscode(srcAudio)
	}

	if decision.Copy {
		s.logger.Debug().Int32("audio", idx).Str("codec", "copy").
			Msg("cassette: audio is HLS-compatible, transmuxing (no re-encode)")
	} else {
		s.logger.Debug().Int32("audio", idx).
			Str("codec", decision.Codec).
			Str("bitrate", decision.Bitrate).
			Str("channels", decision.Channels).
			Msg("cassette: audio needs re-encode")
	}

	buildArgs := func(_ string) []string {
		args := []string{
			"-map", fmt.Sprintf("0:a:%d", idx),
			"-c:a", decision.Codec,
		}
		if !decision.Copy {
			args = append(args, "-ac", decision.Channels)
			if decision.Bitrate != "" {
				args = append(args, "-b:a", decision.Bitrate)
			}
		}
		return args
	}

	outFmt := func(eid int) string {
		return filepath.Join(s.Out, fmt.Sprintf("segment-a%d-%d-%%d.ts", idx, eid))
	}

	p := NewPipeline(PipelineConfig{
		Kind:       AudioKind,
		Label:      fmt.Sprintf("audio %d", idx),
		Session:    s,
		Settings:   s.settings,
		Governor:   s.governor,
		Logger:     s.logger,
		BuildArgs:  buildArgs,
		OutPathFmt: outFmt,
	})
	s.audios[idx] = p
	return p, nil
}

// lifecycle

// beginStop records that n pipelines were dropped and are being stopped. Call it under videosMu
// or audiosMu, in the same critical section that drops them, so a pipeline created after the drop
// sees it.
func (s *Session) beginStop(n int) {
	if n == 0 {
		return
	}
	s.stoppingMu.Lock()
	defer s.stoppingMu.Unlock()
	if s.stopping == 0 {
		s.stopped = make(chan struct{})
	}
	s.stopping += n
}

// endStop records that n dropped pipelines have stopped (Pipeline.Kill returned).
func (s *Session) endStop(n int) {
	if n == 0 {
		return
	}
	s.stoppingMu.Lock()
	defer s.stoppingMu.Unlock()
	s.stopping -= n
	if s.stopping == 0 {
		close(s.stopped)
	}
}

// waitStops waits until no dropped pipeline of the session is being stopped any more: their
// ffmpeg has exited and removed the segment files it didn't finish (#255). It holds no lock while
// it waits; ctx is the waiting pipeline's (stopping it ends the wait).
func (s *Session) waitStops(ctx context.Context) error {
	s.stoppingMu.Lock()
	if s.stopping == 0 {
		s.stoppingMu.Unlock()
		return nil
	}
	stopped := s.stopped
	s.stoppingMu.Unlock()
	select {
	case <-stopped:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Kill stops all running encode pipelines and drops them. A killed pipeline can't encode again
// (its context is cancelled for good), so the next request for the file (a client that came back
// to it) must get a new one; a dropped pipeline's segments on disk are reclaimed by the new one.
// The pipelines are stopped after the locks are released: Pipeline.Kill waits for ffmpeg to exit.
func (s *Session) Kill() {
	s.videosMu.Lock()
	videos := s.videos
	s.videos = make(map[Quality]*Pipeline)
	s.beginStop(len(videos))
	s.videosMu.Unlock()

	s.audiosMu.Lock()
	audios := s.audios
	s.audios = make(map[int32]*Pipeline)
	s.beginStop(len(audios))
	s.audiosMu.Unlock()

	for _, p := range videos {
		p.Kill()
	}
	s.endStop(len(videos))
	for _, p := range audios {
		p.Kill()
	}
	s.endStop(len(audios))
}

// Destroy stops everything and removes output directory
func (s *Session) Destroy() {
	s.logger.Debug().Str("path", s.Path).Msg("cassette: destroying session")
	s.shutdown()
	_ = os.RemoveAll(s.Out)
}

// shutdown marks the session destroyed (it creates no pipeline any more) and stops its
// pipelines, but keeps its output: a newer session of the same file may already use it.
func (s *Session) shutdown() {
	s.videosMu.Lock()
	s.audiosMu.Lock()
	s.destroyed = true
	s.audiosMu.Unlock()
	s.videosMu.Unlock()
	s.Kill()
}
