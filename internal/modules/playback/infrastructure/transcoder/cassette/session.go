package cassette

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
	"seanime/internal/util"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
)

// Session represents a per-file transcode session
type Session struct {
	// ready is closed once the first keyframes are known or could not be read.
	ready chan struct{}
	// err is set if initialization fails (written before ready is closed).
	err error

	// Key names the session; Input is what its ffmpeg reads.
	Key    SessionKey
	Input  string
	Remote bool
	// copy is the copy plan of a copy session (nil otherwise).
	copy *CopyPlan
	// encode is the plan of a converted session (nil otherwise).
	encode    *EncodePlan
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

	// droppedVideos and droppedAudios hold the last pipeline dropped for each quality or audio
	// track (guarded by videosMu and audiosMu): the next pipeline of that quality or track writes
	// to the same segment files, so it waits for that one to stop first (Pipeline.previous).
	droppedVideos map[Quality]*Pipeline
	droppedAudios map[int32]*Pipeline

	// id (random, set once) and generation (numbers the session's pipelines) are part of the
	// segment file names, so two pipelines (one still stopping, one new) never write, reuse or
	// delete the same file: not in the same session, and not across sessions of the same file,
	// which share the folder (a failed session dropped without removing it, a Destroy that gave
	// up waiting, a new transcoder while an old ffmpeg is stuck).
	id         string
	generation atomic.Int64

	// finished records, per quality or audio track (Pipeline.reuseKey), the segment files an
	// ffmpeg listed as complete: the only ones a later pipeline may reuse. completedMu is a leaf
	// lock (taken under videosMu or audiosMu when a pipeline is made).
	completedMu sync.Mutex
	finished    map[string]map[int32]string

	settings *Settings
	governor *Governor
	logger   *zerolog.Logger

	// diskForgotten is set (under the disk budget's lock, and only read under it) once the
	// session left the disk accounting: a segment listed afterwards isn't accounted. A flag on the
	// session, not a set in the budget, so the budget keeps no destroyed session alive.
	diskForgotten bool
}

// NewSession creates a transcode session and starts keyframe extraction
func NewSession(
	src Source,
	settings *Settings,
	governor *Governor,
	keyframes *keyframeCache,
	logger *zerolog.Logger,
) *Session {
	s := &Session{
		ready:  make(chan struct{}),
		Key:    src.Key,
		Input:  src.Input,
		Remote: src.Remote,
		copy:   src.Copy,
		encode: src.Encode,
		Out:    filepath.Join(settings.StreamDir, src.Hash),
		id:     newSessionID(),
		videos: make(map[Quality]*Pipeline),
		audios: make(map[int32]*Pipeline),

		droppedVideos: make(map[Quality]*Pipeline),
		droppedAudios: make(map[int32]*Pipeline),
		finished:      make(map[string]map[int32]string),
		Info:          src.MediaInfo,
		Ladder:        ladderFor(src),
		settings:      settings,
		governor:      governor,
		logger:        logger,
	}

	if src.Remote && len(src.Keyframes) == 0 {
		// A remote file's keyframes come from its Cues (or, for a converted stream, from fixed
		// segment times): reading them with ffprobe would download the whole file, through a URL
		// without the input whitelists.
		s.err = ErrRemoteNeedsKeyframes
		close(s.ready)
		return s
	}
	if src.Copy == nil && src.Encode == nil && !settings.cpuEncodingAllowed && cpuEncodes(settings.HwAccel) {
		// No hardware encoder: the local files' transcoder offers only the original copied as it
		// is (video is never encoded on the CPU, plan #100 §4.5).
		kept := s.Ladder[:0:0]
		for _, e := range s.Ladder {
			if e.Quality == Original && e.OriginalCanTransmux {
				kept = append(kept, e)
			}
		}
		s.Ladder = kept
	}

	if len(src.Keyframes) > 0 {
		// The keyframes are known (the file's Cues): nothing to extract.
		s.Keyframes = completeKeyframeIndex(src.Hash, src.Keyframes)
		close(s.ready)
		return s
	}

	go func() {
		defer close(s.ready)
		// A panic fails the session like an extraction error (written before ready is closed):
		// its waiting requests get the error, and the next request starts a new session.
		defer util.HandlePanicInModuleThen(panicModule, func() {
			s.Keyframes, s.err = nil, errPanicked("reading the keyframes")
		})
		runHook(settings.hooks.sessionInit)
		duration := 0.0
		if src.MediaInfo != nil {
			duration = float64(src.MediaInfo.Duration)
		}
		s.Keyframes, s.err = keyframes.getOrExtractKeyframes(src.Input, src.Hash, duration, settings, logger)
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
		// A panic answers an error instead of leaving the request waiting (ch has room for the one
		// answer; the send never blocks).
		defer util.HandlePanicInModuleThen(panicModule, func() {
			select {
			case ch <- result{"", errPanicked(fmt.Sprintf("preparing video segment %d (%s)", seg, q))}:
			default:
			}
		})
		runHook(s.settings.hooks.videoSegment)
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

	s.logger.Trace().Str("session", string(s.Key)).Str("quality", string(q)).
		Msg("cassette: creating video pipeline")

	if s.copy != nil && q != Original {
		return nil, fmt.Errorf("cassette: a copy session only has the original quality, not %s", q)
	}
	if s.encode != nil {
		return s.newEncodedPipelineLocked(q)
	}
	if !s.settings.cpuEncodingAllowed && cpuEncodes(s.settings.HwAccel) && !s.originalTransmuxes(q) {
		// Video is never encoded on the CPU (plan #100 §4.5): the local files' transcoder
		// only repackages without a GPU encoder.
		return nil, ErrCPUEncodingDisabled
	}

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

	gen := s.generation.Add(1)
	outFmt := func(eid int) string {
		return filepath.Join(s.Out, fmt.Sprintf("segment-%s-s%s-g%d-%d-%%d.ts", q, s.id, gen, eid))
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
		ReuseKey:   "video " + string(q),
		Previous:   s.droppedVideos[q],
	})
	delete(s.droppedVideos, q)
	s.videos[q] = p
	return p, nil
}

// cpuEncodes reports whether a hardware profile encodes on the CPU. Only known hardware encoders
// (and "copy") count as not on the CPU: an allow-list, since a custom profile may name any
// encoder ("h264" alone is libx264; libopenh264, mpeg4, libkvazaar, librav1e... all run on the
// CPU), and a profile that names none gets ffmpeg's default, libx264.
func cpuEncodes(hw HwAccelProfile) bool {
	if hw.Name == "disabled" {
		return true
	}
	named := false
	for i, f := range hw.EncodeFlags {
		if !isVideoCodecFlag(f) || i+1 >= len(hw.EncodeFlags) {
			continue
		}
		named = true
		if !hardwareVideoEncoder(hw.EncodeFlags[i+1]) {
			return true
		}
	}
	return !named
}

// isVideoCodecFlag reports whether f chooses the video encoder.
func isVideoCodecFlag(f string) bool {
	switch f {
	case "-c:v", "-codec:v", "-vcodec":
		return true
	}
	return strings.HasPrefix(f, "-c:v:") || strings.HasPrefix(f, "-codec:v:")
}

// hardwareVideoEncoder reports whether ffmpeg's encoder e runs on a GPU or media engine (or
// copies the video).
func hardwareVideoEncoder(e string) bool {
	if e == "copy" {
		return true
	}
	for _, suffix := range []string{"_nvenc", "_qsv", "_vaapi", "_videotoolbox"} {
		if strings.HasSuffix(e, suffix) && len(e) > len(suffix) {
			return true
		}
	}
	return false
}

// originalTransmuxes reports whether quality q is the original copied as it is.
func (s *Session) originalTransmuxes(q Quality) bool {
	if q != Original {
		return false
	}
	for _, e := range s.Ladder {
		if e.Quality == Original {
			return e.OriginalCanTransmux
		}
	}
	return false
}

// newEncodedPipelineLocked makes the pipeline of a converted session's tier q (videosMu held):
// the plan's encoder decides how the input is decoded and how the tier is encoded; the budget's
// check runs before each of its ffmpeg.
func (s *Session) newEncodedPipelineLocked(q Quality) (*Pipeline, error) {
	tier, ok := s.encode.tier(q)
	if !ok {
		return nil, fmt.Errorf("cassette: this converted session has no %s quality", q)
	}
	input, output := s.encode.Encoder.Args(s.encode.Input, tier)
	gen := s.generation.Add(1)
	outFmt := func(eid int) string {
		return filepath.Join(s.Out, fmt.Sprintf("segment-%s-s%s-g%d-%d-%%d.ts", q, s.id, gen, eid))
	}
	p := NewPipeline(PipelineConfig{
		Kind:        VideoKind,
		Label:       fmt.Sprintf("video (%s, %s)", q, s.encode.Encoder.Name()),
		Session:     s,
		Settings:    s.settings,
		Governor:    s.governor,
		Logger:      s.logger,
		BuildArgs:   func(string) []string { return output },
		InputArgs:   input,
		BeforeStart: s.encode.BeforeProcess,
		OutPathFmt:  outFmt,
		ReuseKey:    "video " + string(q),
		Previous:    s.droppedVideos[q],
	})
	delete(s.droppedVideos, q)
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

	s.logger.Trace().Str("session", string(s.Key)).Int32("audio", idx).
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
	if s.copy != nil {
		if planned, ok := s.copy.Audio[idx]; ok {
			decision = planned
		}
	}
	if s.encode != nil {
		if planned, ok := s.encode.Audio[idx]; ok {
			decision = planned
		}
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

	gen := s.generation.Add(1)
	outFmt := func(eid int) string {
		return filepath.Join(s.Out, fmt.Sprintf("segment-a%d-s%s-g%d-%d-%%d.ts", idx, s.id, gen, eid))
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
		ReuseKey:   fmt.Sprintf("audio %d", idx),
		Previous:   s.droppedAudios[idx],
	})
	delete(s.droppedAudios, idx)
	s.audios[idx] = p
	return p, nil
}

// newSessionID returns a random id for a session's segment file names (unique across sessions
// and transcoders, which a counter in one of them wouldn't be).
func newSessionID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// lifecycle

// recordFinishedSegment records that an ffmpeg of the quality or track key listed seg as complete
// in path: later pipelines of that quality or track may serve it.
func (s *Session) recordFinishedSegment(key string, seg int32, path string) {
	s.completedMu.Lock()
	defer s.completedMu.Unlock()
	if s.finished[key] == nil {
		s.finished[key] = make(map[int32]string)
	}
	s.finished[key][seg] = path
}

// segmentProtected reports whether seg is, for any running pipeline of the quality or track, the
// segment its player asked for last or one of the next three: a segment reused by a
// newer pipeline is protected by that pipeline's requests too, so it isn't unlinked between the
// request that got its path and the answer that serves the file.
func (s *Session) segmentProtected(reuseKey string, seg int32) bool {
	for _, p := range s.pipelinesOf(reuseKey) {
		last := p.lastRequested.Load()
		if seg >= last && seg <= last+protectedAhead {
			return true
		}
	}
	return false
}

// pipelinesOf returns the session's running pipelines of the quality or track (a dropped one
// serves no request any more).
func (s *Session) pipelinesOf(reuseKey string) []*Pipeline {
	var out []*Pipeline
	s.videosMu.Lock()
	for _, p := range s.videos {
		if p.reuseKey == reuseKey {
			out = append(out, p)
		}
	}
	s.videosMu.Unlock()
	s.audiosMu.Lock()
	for _, p := range s.audios {
		if p.reuseKey == reuseKey {
			out = append(out, p)
		}
	}
	s.audiosMu.Unlock()
	return out
}

// segmentBusy reports whether a running ffmpeg of the quality or track is at seg (the segment it
// listed last): a request for seg counts on that head, so its file must stay.
func (s *Session) segmentBusy(reuseKey string, seg int32) bool {
	var pipelines []*Pipeline
	s.videosMu.Lock()
	for _, p := range s.videos {
		pipelines = append(pipelines, p)
	}
	s.videosMu.Unlock()
	s.audiosMu.Lock()
	for _, p := range s.audios {
		pipelines = append(pipelines, p)
	}
	s.audiosMu.Unlock()
	for _, p := range pipelines {
		if p.reuseKey != reuseKey {
			continue
		}
		p.headsMu.RLock()
		for _, h := range p.heads {
			if h.segment == seg {
				p.headsMu.RUnlock()
				return true
			}
		}
		p.headsMu.RUnlock()
	}
	return false
}

// evictSegment removes a finished segment's file to stay within the disk caps: it is no longer
// reused by later pipelines, every pipeline of its quality or track that serves it from that
// file makes it again when asked, and the file is deleted.
func (s *Session) evictSegment(reuseKey string, seg int32, path string) {
	s.completedMu.Lock()
	if s.finished[reuseKey][seg] == path {
		delete(s.finished[reuseKey], seg)
	}
	s.completedMu.Unlock()

	var pipelines []*Pipeline
	s.videosMu.Lock()
	for _, p := range s.videos {
		pipelines = append(pipelines, p)
	}
	s.videosMu.Unlock()
	s.audiosMu.Lock()
	for _, p := range s.audios {
		pipelines = append(pipelines, p)
	}
	s.audiosMu.Unlock()
	for _, p := range pipelines {
		if p.reuseKey == reuseKey {
			p.segments.Unmark(seg, path)
		}
	}
	_ = os.Remove(path)
	s.logger.Trace().Str("session", string(s.Key)).Int32("segment", seg).Str("pipeline", reuseKey).
		Msg("cassette: removed an old segment to stay within the disk caps")
}

// finishedSegments returns a copy of the finished segments of the quality or track key.
func (s *Session) finishedSegments(key string) map[int32]string {
	s.completedMu.Lock()
	defer s.completedMu.Unlock()
	out := make(map[int32]string, len(s.finished[key]))
	for seg, path := range s.finished[key] {
		out[seg] = path
	}
	return out
}

// sessionStopLimit bounds how long Destroy waits for a session's ffmpeg processes to exit
// before it removes the output anyway (one stuck on a hung disk never exits).
const sessionStopLimit = 10 * time.Second

// Kill stops all running encode pipelines and drops them, without waiting: every pipeline is
// told to stop first (after the locks are released), and the returned channel is closed once all
// have stopped, so one stuck ffmpeg doesn't keep the others running. A killed pipeline can't
// encode again (its context is cancelled for good), so the next request for the file (a client
// that came back to it) must get a new one; it reuses the segments the dropped one finished.
func (s *Session) Kill() <-chan struct{} {
	s.videosMu.Lock()
	videos := s.videos
	s.videos = make(map[Quality]*Pipeline)
	for q, p := range videos {
		s.droppedVideos[q] = p
	}
	s.videosMu.Unlock()

	s.audiosMu.Lock()
	audios := s.audios
	s.audios = make(map[int32]*Pipeline)
	for idx, p := range audios {
		s.droppedAudios[idx] = p
	}
	s.audiosMu.Unlock()

	stops := make([]<-chan struct{}, 0, len(videos)+len(audios))
	for _, p := range videos {
		stops = append(stops, p.Stop())
	}
	for _, p := range audios {
		stops = append(stops, p.Stop())
	}
	all := make(chan struct{})
	go func() {
		defer close(all)
		defer util.RecoverInModule(panicModule)
		for _, stopped := range stops {
			<-stopped
		}
	}()
	return all
}

// Destroy stops everything and removes the output directory, once the pipelines have stopped or
// after sessionStopLimit (a stuck ffmpeg must not keep its session's cleanup waiting forever).
func (s *Session) Destroy() {
	s.logger.Debug().Str("session", string(s.Key)).Msg("cassette: destroying session")
	stopped := s.shutdown()
	limit := time.NewTimer(sessionStopLimit)
	defer limit.Stop()
	select {
	case <-stopped:
	case <-limit.C:
		s.logger.Warn().Str("session", string(s.Key)).Msg("cassette: an ffmpeg didn't exit, removing the session's files anyway")
	}
	_ = os.RemoveAll(s.Out)
	if s.settings.disk != nil {
		s.settings.disk.forgetSession(s)
	}
}

// shutdown marks the session destroyed (it creates no pipeline any more) and stops its
// pipelines, but keeps its output: a newer session of the same file may already use it. It
// doesn't wait: the channel is closed once the pipelines have stopped.
func (s *Session) shutdown() <-chan struct{} {
	s.videosMu.Lock()
	s.audiosMu.Lock()
	s.destroyed = true
	s.audiosMu.Unlock()
	s.videosMu.Unlock()
	return s.Kill()
}
