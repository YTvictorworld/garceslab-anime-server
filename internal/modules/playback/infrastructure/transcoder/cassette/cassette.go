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
	"strings"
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
	// SessionDiskCap and TotalDiskCap bound the bytes of segments one session and all sessions
	// keep (0: DefaultSessionDiskCap and DefaultTotalDiskCap).
	SessionDiskCap int64
	TotalDiskCap   int64
	// AllowCPUVideoEncoding lets the local files' transcoder encode video with libx264 when it has
	// no hardware encoder (tests; otherwise only GARCESLAB_VIDEO_ENCODER=x264 allows it).
	AllowCPUVideoEncoding bool
	// DiskBudget, when set, is the budget this converter shares with the server's other ones
	// (the caps above are then the budget's, not these).
	DiskBudget *DiskBudget
}

// ErrCPUEncodingDisabled is a quality that would encode video on the CPU: the server never does
// (plan #100 §4.5); only the original copied as it is plays without a GPU encoder.
var ErrCPUEncodingDisabled = errors.New("cassette: this server converts video only on the GPU")

// ErrDestroyed is returned by a transcoder (or one of its sessions) after Destroy: a request that
// still holds it gets an error and starts nothing (the player asks again and gets the current one).
var ErrDestroyed = errors.New("cassette: the transcoder was restarted, try again")

// Cassette is the top-level transcoding orchestrator.
// it manages sessions, client tracking, and resource allocation.
type Cassette struct {
	sessions   sync.Map // map[SessionKey]*Session
	sessionsMu sync.Mutex
	// destroyed is set by Destroy (guarded by sessionsMu): no session is created after it.
	destroyed bool
	// closedKeys remembers, for closedKeyMemory, the sessions CloseSession ended (guarded by
	// sessionsMu): a late request for one gets ErrSessionClosed instead of starting it again.
	closedKeys map[SessionKey]time.Time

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
			disk:        diskBudgetFor(opts),

			cpuEncodingAllowed: opts.AllowCPUVideoEncoding || CPUEncodingAllowed(os.Getenv),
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

// getSession returns the session of a local file (the local-file routes' key: its path).
func (c *Cassette) getSession(
	ctx context.Context,
	filePath, hash string,
	mediaInfo *videofile.MediaInfo,
) (*Session, error) {
	return c.sessionFor(ctx, FileSource(filePath, hash, mediaInfo))
}

// sessionFor returns the source's session once its keyframes are ready. The wait ends with the
// request (ctx). A session whose keyframes could not be read is forgotten and stopped, so the next
// request starts a new one (and a new extraction).
func (c *Cassette) sessionFor(ctx context.Context, src Source) (*Session, error) {
	c.sessionsMu.Lock()
	if c.destroyed {
		c.sessionsMu.Unlock()
		return nil, ErrDestroyed
	}
	if _, closed := c.closedKeys[src.Key]; closed {
		c.sessionsMu.Unlock()
		return nil, ErrSessionClosed
	}
	var s *Session
	if v, ok := c.sessions.Load(src.Key); ok {
		s = v.(*Session)
	} else {
		s = NewSession(src, &c.settings, c.governor, c.keyframes, c.logger)
		c.sessions.Store(src.Key, s)
	}
	c.sessionsMu.Unlock()

	if err := s.WaitReady(ctx); err != nil {
		if ctx.Err() != nil {
			// This request went away; the session is fine for the next one.
			return nil, err
		}
		// Forget the failed session (not a newer one stored meanwhile): the next request tries
		// again. Stop the pipelines it may have started before its keyframes failed.
		if c.sessions.CompareAndDelete(src.Key, s) {
			s.shutdown()
		}
		return nil, err
	}
	return s, nil
}

// getSessionByPath returns the session of a local file.
func (c *Cassette) getSessionByPath(filePath string) *Session {
	return c.lookupSession(fileKey(filePath))
}

// lookupSession returns the session with this key (nil if there is none).
func (c *Cassette) lookupSession(key SessionKey) *Session {
	v, ok := c.sessions.Load(key)
	if !ok {
		return nil
	}
	return v.(*Session)
}

// destroySession removes and destroys a session
func (c *Cassette) destroySession(key SessionKey) {
	v, ok := c.sessions.LoadAndDelete(key)
	if !ok {
		return
	}
	v.(*Session).Destroy()
	c.tracker.sessionClosed(key)
}

// diskBudgetFor is the converter's budget: the shared one, else its own.
func diskBudgetFor(opts *NewCassetteOptions) *DiskBudget {
	if opts.DiskBudget != nil {
		return opts.DiskBudget
	}
	return NewDiskBudget(opts.SessionDiskCap, opts.TotalDiskCap)
}

// closedKeyMemory is how long a closed session's key is refused: longer than any player keeps
// asking for a stream it was told ended.
const closedKeyMemory = 10 * time.Minute

// CloseSession ends one session: its ffmpeg processes stop and its segments are removed. The
// other sessions go on. It reports whether there was such a session.
func (c *Cassette) CloseSession(key SessionKey) bool {
	c.sessionsMu.Lock()
	now := time.Now()
	if c.closedKeys == nil {
		c.closedKeys = map[SessionKey]time.Time{}
	}
	for k, at := range c.closedKeys {
		if now.Sub(at) > closedKeyMemory {
			delete(c.closedKeys, k)
		}
	}
	if !strings.HasPrefix(string(key), "file:") {
		// A local file's session may be opened again by the next play of the file; a playback
		// session's key (random per playback) never legitimately comes back.
		c.closedKeys[key] = now
	}
	v, ok := c.sessions.LoadAndDelete(key)
	c.sessionsMu.Unlock()
	if !ok {
		return false
	}
	v.(*Session).Destroy()
	c.tracker.sessionClosed(key)
	return true
}

// HasSession reports whether a session with this key is open.
func (c *Cassette) HasSession(key SessionKey) bool {
	return c.lookupSession(key) != nil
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

// SessionMaster returns the hls master playlist of the source's session.
func (c *Cassette) SessionMaster(ctx context.Context, src Source, client, token string) (string, error) {
	start := time.Now()
	s, err := c.sessionFor(ctx, src)
	if err != nil {
		return "", err
	}
	c.sendClientInfo(ClientInfo{
		Client: client, Session: src.Key,
		Quality: nil, Audio: -1, Head: -1,
	})
	c.logger.Trace().Dur("elapsed", time.Since(start)).Msg("cassette: GetMaster")
	return s.GetMaster(token), nil
}

// SessionVideoIndex returns the hls variant playlist for a video quality (fetching a variant is
// just a probe).
func (c *Cassette) SessionVideoIndex(ctx context.Context, src Source, quality Quality, token string) (string, error) {
	s, err := c.sessionFor(ctx, src)
	if err != nil {
		return "", err
	}
	return s.GetVideoIndex(quality, token)
}

// SessionAudioIndex returns the hls variant playlist for an audio track.
func (c *Cassette) SessionAudioIndex(ctx context.Context, src Source, audio int32, token string) (string, error) {
	s, err := c.sessionFor(ctx, src)
	if err != nil {
		return "", err
	}
	return s.GetAudioIndex(audio, token)
}

// SessionVideoSegment returns the path to a transcoded video segment file.
func (c *Cassette) SessionVideoSegment(ctx context.Context, src Source, quality Quality, segment int32, client string) (string, error) {
	s, err := c.sessionFor(ctx, src)
	if err != nil {
		return "", err
	}
	c.sendClientInfo(ClientInfo{
		Client: client, Session: src.Key,
		Quality: &quality, Audio: -1, Head: segment,
	})
	return s.GetVideoSegment(ctx, quality, segment)
}

// SessionAudioSegment returns the path to a transcoded audio segment file.
func (c *Cassette) SessionAudioSegment(ctx context.Context, src Source, audio, segment int32, client string) (string, error) {
	s, err := c.sessionFor(ctx, src)
	if err != nil {
		return "", err
	}
	c.sendClientInfo(ClientInfo{
		Client: client, Session: src.Key,
		Quality: nil, Audio: audio, Head: segment,
	})
	return s.GetAudioSegment(ctx, audio, segment)
}

// The local-file adapter: the transcoder's routes for local files name the file, and its path is
// the session's key (FileSource).

// GetMaster returns the hls master playlist
func (c *Cassette) GetMaster(
	ctx context.Context,
	filePath, hash string,
	mediaInfo *videofile.MediaInfo,
	client string,
	token string,
) (string, error) {
	return c.SessionMaster(ctx, FileSource(filePath, hash, mediaInfo), client, token)
}

// GetVideoIndex returns the hls variant playlist for video quality.
func (c *Cassette) GetVideoIndex(
	ctx context.Context,
	filePath, hash string,
	mediaInfo *videofile.MediaInfo,
	quality Quality,
	client string,
	token string,
) (string, error) {
	return c.SessionVideoIndex(ctx, FileSource(filePath, hash, mediaInfo), quality, token)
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
	return c.SessionAudioIndex(ctx, FileSource(filePath, hash, mediaInfo), audio, token)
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
	return c.SessionVideoSegment(ctx, FileSource(filePath, hash, mediaInfo), quality, segment, client)
}

// GetAudioSegment returns the path to a transcoded audio segment file.
func (c *Cassette) GetAudioSegment(
	ctx context.Context,
	filePath, hash string,
	mediaInfo *videofile.MediaInfo,
	audio, segment int32,
	client string,
) (string, error) {
	return c.SessionAudioSegment(ctx, FileSource(filePath, hash, mediaInfo), audio, segment, client)
}
