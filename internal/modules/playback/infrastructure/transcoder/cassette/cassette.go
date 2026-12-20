package cassette

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
	"seanime/internal/util"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// NewCassetteOptions configuration for the transcoder
type NewCassetteOptions struct {
	Logger                *zerolog.Logger
	HwAccelKind           string
	Preset                string
	TempOutDir            string
	FfmpegPath            string
	FfprobePath           string
	HwAccelCustomSettings string
	// MaxConcurrency limits simultaneous ffmpeg processes. 0 = NumCPU
	MaxConcurrency int
	// FFprobe is the transcoder's ffprobe runner (the media information extractor's).
	FFprobe *videofile.FFprobe
}

// ErrDestroyed is returned by a transcoder (or one of its sessions) after Destroy: a request that
// still holds it gets an error and starts nothing (the player asks again and gets the current one).
var ErrDestroyed = errors.New("cassette: the transcoder was restarted, try again")

// Cassette is the top-level transcoding orchestrator.
// it manages sessions, client tracking, and resource allocation.
type Cassette struct {
	sessions   sync.Map // map[string]*Session keyed by file path.
	sessionsMu sync.Mutex
	// destroyed is set by Destroy (guarded by sessionsMu): no session is created after it.
	destroyed bool

	clientChan chan ClientInfo
	tracker    *ClientTracker
	governor   *Governor
	logger     *zerolog.Logger
	settings   Settings
	// keyframes caches the keyframe indexes by file hash until Destroy (a package variable before
	// refactor step S-15 (d); Destroy cleared it, so its lifetime was already the cassette's).
	keyframes *keyframeCache
	// cancel stops the cassette's context (with ErrDestroyed): it kills the ffprobes still
	// reading keyframes, so none outlives the cassette.
	cancel context.CancelCauseFunc
}

// New creates and returns a cassette instance.
// it prepares the stream directory and initializes the governor and tracker.
func New(opts *NewCassetteOptions) (*Cassette, error) {
	streamDir := filepath.Join(opts.TempOutDir, "streams")
	if err := os.MkdirAll(streamDir, 0755); err != nil {
		return nil, fmt.Errorf("cassette: failed to create stream dir: %w", err)
	}

	// clear stale segment dirs from previous runs.
	entries, err := os.ReadDir(streamDir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		_ = os.RemoveAll(path.Join(streamDir, e.Name()))
	}

	hwAccel := BuildHwAccelProfile(HwAccelOptions{
		Kind:           opts.HwAccelKind,
		Preset:         opts.Preset,
		CustomSettings: opts.HwAccelCustomSettings,
	}, opts.FfmpegPath, opts.Logger)

	ctx, cancel := context.WithCancelCause(context.Background())
	c := &Cassette{
		cancel:     cancel,
		clientChan: make(chan ClientInfo, 1024),
		governor:   NewGovernor(opts.MaxConcurrency, hwAccel.Name != "disabled", opts.Logger),
		logger:     opts.Logger,
		settings: Settings{
			StreamDir:   streamDir,
			HwAccel:     hwAccel,
			FfmpegPath:  opts.FfmpegPath,
			FfprobePath: opts.FfprobePath,
			FFprobe:     opts.FFprobe,
		},
		keyframes: newKeyframeCache(ctx),
	}
	c.tracker = NewClientTracker(c)

	c.logger.Info().
		Str("hwaccel", hwAccel.Name).
		Int("maxConcurrency", c.governor.maxSlot).
		Msg("cassette: initialised")

	return c, nil
}

// GetSettings returns the current settings.
func (c *Cassette) GetSettings() *Settings {
	return &c.settings
}

// GovernorStats returns the resource governor metrics.
func (c *Cassette) GovernorStats() GovernorStats {
	return c.governor.Stats()
}

// Destroy stops all sessions and clears the output directory.
func (c *Cassette) Destroy() {
	defer func() {
		if r := recover(); r != nil {
			c.logger.Warn().Interface("recover", r).Msg("cassette: recovered during destroy")
		}
	}()

	// No new session from here on: a request still holding this cassette gets ErrDestroyed.
	c.sessionsMu.Lock()
	c.destroyed = true
	c.sessionsMu.Unlock()
	// Kill the keyframe extractions still running: their waiting requests get the error.
	c.cancel(ErrDestroyed)

	c.tracker.Stop()
	c.logger.Debug().Msg("cassette: destroying all sessions")

	// Destroy the sessions in parallel: each waits (boundedly) for its ffmpeg to exit, and a
	// stuck one must not delay the others.
	var destroying sync.WaitGroup
	c.sessions.Range(func(key, value any) bool {
		if s, ok := value.(*Session); ok {
			destroying.Add(1)
			go func() {
				defer destroying.Done()
				defer util.RecoverInModule(panicModule)
				s.Destroy()
			}()
		}
		c.sessions.Delete(key)
		return true
	})
	destroying.Wait()

	// clear keyframe cache
	c.keyframes.clear()

	c.logger.Debug().Msg("cassette: destroyed")
}

// session management

// getSession returns the file's session once its keyframes are ready. The wait ends with the
// request (ctx). A session whose keyframes could not be read is forgotten and stopped, so the next
// request starts a new one (and a new extraction).
func (c *Cassette) getSession(
	ctx context.Context,
	filePath, hash string,
	mediaInfo *videofile.MediaInfo,
) (*Session, error) {
	c.sessionsMu.Lock()
	if c.destroyed {
		c.sessionsMu.Unlock()
		return nil, ErrDestroyed
	}
	var s *Session
	if v, ok := c.sessions.Load(filePath); ok {
		s = v.(*Session)
	} else {
		s = NewSession(filePath, hash, mediaInfo, &c.settings, c.governor, c.keyframes, c.logger)
		c.sessions.Store(filePath, s)
	}
	c.sessionsMu.Unlock()

	if err := s.WaitReady(ctx); err != nil {
		if ctx.Err() != nil {
			// This request went away; the session is fine for the next one.
			return nil, err
		}
		// Forget the failed session (not a newer one stored meanwhile): the next request tries
		// again. Stop the pipelines it may have started before its keyframes failed.
		if c.sessions.CompareAndDelete(filePath, s) {
			s.shutdown()
		}
		return nil, err
	}
	return s, nil
}

// getSessionByPath returns the session for a path
func (c *Cassette) getSessionByPath(filePath string) *Session {
	v, ok := c.sessions.Load(filePath)
	if !ok {
		return nil
	}
	return v.(*Session)
}

// destroySession removes and destroys a session
func (c *Cassette) destroySession(filePath string) {
	v, ok := c.sessions.LoadAndDelete(filePath)
	if !ok {
		return
	}
	v.(*Session).Destroy()
}

// public api

func (c *Cassette) sendClientInfo(info ClientInfo) {
	select {
	case c.clientChan <- info:
	default:
		// channel full, drop update
		c.logger.Warn().Msg("cassette: client channel full, dropping update")
	}
}

// GetMaster returns the hls master playlist
func (c *Cassette) GetMaster(
	ctx context.Context,
	filePath, hash string,
	mediaInfo *videofile.MediaInfo,
	client string,
	token string,
) (string, error) {
	start := time.Now()
	s, err := c.getSession(ctx, filePath, hash, mediaInfo)
	if err != nil {
		return "", err
	}
	c.sendClientInfo(ClientInfo{
		Client: client, Path: filePath,
		Quality: nil, Audio: -1, Head: -1,
	})
	c.logger.Trace().Dur("elapsed", time.Since(start)).Msg("cassette: GetMaster")
	return s.GetMaster(token), nil
}

// GetVideoIndex returns the hls variant playlist for video quality.
// fetching a variant is just a probe.
func (c *Cassette) GetVideoIndex(
	ctx context.Context,
	filePath, hash string,
	mediaInfo *videofile.MediaInfo,
	quality Quality,
	client string,
	token string,
) (string, error) {
	s, err := c.getSession(ctx, filePath, hash, mediaInfo)
	if err != nil {
		return "", err
	}
	return s.GetVideoIndex(quality, token)
}

// GetAudioIndex returns the hls variant playlist for an audio track.
func (c *Cassette) GetAudioIndex(
	ctx context.Context,
	filePath, hash string,
	mediaInfo *videofile.MediaInfo,
	audio int32,
	client string,
	token string,
) (string, error) {
	s, err := c.getSession(ctx, filePath, hash, mediaInfo)
	if err != nil {
		return "", err
	}
	return s.GetAudioIndex(audio, token)
}

// GetVideoSegment returns the path to a transcoded video segment file.
func (c *Cassette) GetVideoSegment(
	ctx context.Context,
	filePath, hash string,
	mediaInfo *videofile.MediaInfo,
	quality Quality,
	segment int32,
	client string,
) (string, error) {
	s, err := c.getSession(ctx, filePath, hash, mediaInfo)
	if err != nil {
		return "", err
	}
	c.sendClientInfo(ClientInfo{
		Client: client, Path: filePath,
		Quality: &quality, Audio: -1, Head: segment,
	})
	return s.GetVideoSegment(ctx, quality, segment)
}

// GetAudioSegment returns the path to a transcoded audio segment file.
func (c *Cassette) GetAudioSegment(
	ctx context.Context,
	filePath, hash string,
	mediaInfo *videofile.MediaInfo,
	audio, segment int32,
	client string,
) (string, error) {
	s, err := c.getSession(ctx, filePath, hash, mediaInfo)
	if err != nil {
		return "", err
	}
	c.sendClientInfo(ClientInfo{
		Client: client, Path: filePath,
		Quality: nil, Audio: audio, Head: segment,
	})
	return s.GetAudioSegment(ctx, audio, segment)
}
