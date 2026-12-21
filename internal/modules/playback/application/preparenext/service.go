package preparenext

import (
	"context"
	"errors"
	"strings"
	"sync"

	debrid "seanime/internal/modules/debrid/contracts"
	library "seanime/internal/modules/library/contracts"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/shared/logging"
	"seanime/internal/util"

	"github.com/rs/zerolog"
)

// Deps are what the use case needs (Settings, Clock, Publish and Logger may be nil).
type Deps struct {
	Finder   Finder
	Adder    Adder
	Catalog  Catalog
	Settings Settings
	Clock    Clock
	Publish  Publisher
	Logger   *zerolog.Logger
	// Disabled turns the whole feature off (SEANIME_PREPARE_NEXT_EPISODE=0).
	Disabled bool
	// ProfileContext returns ctx carrying the profile (nil: a profile with only its id).
	ProfileContext func(ctx context.Context, profileID int64) context.Context
}

// entry is a profile's preparation and the release it chose.
type entry struct {
	next domain.PreparedNext
	pick Pick
}

// Service keeps one preparation per profile, in memory.
type Service struct {
	d   Deps
	ctx context.Context
	// cancel stops the searches in flight (Close).
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	entries map[int64]*entry
	// busy: a search or an add of the profile is running (one at a time per profile).
	busy map[int64]bool
}

// New builds the use case.
func New(d Deps) *Service {
	if d.Clock == nil {
		d.Clock = systemClock{}
	}
	if d.ProfileContext == nil {
		d.ProfileContext = func(ctx context.Context, profileID int64) context.Context {
			return profiles.WithProfile(ctx, &profiles.Profile{ID: profileID})
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{d: d, ctx: ctx, cancel: cancel, entries: map[int64]*entry{}, busy: map[int64]bool{}}
}

// Close stops the work in flight and waits for it.
func (s *Service) Close() {
	s.cancel()
	s.wg.Wait()
}

// wait waits for the work in flight (tests).
func (s *Service) wait() { s.wg.Wait() }

func (s *Service) key(ctx context.Context) string {
	if s.d.Settings == nil {
		return ""
	}
	return s.d.Settings.Key(ctx)
}

func (s *Service) current(pid int64) *domain.PreparedNext {
	if e := s.entries[pid]; e != nil {
		next := e.next
		return &next
	}
	return nil
}

// OnProgress handles a profile's position in an episode (library.EpisodeProgressEvent, every
// ~15 s from the TV). The search and the add run in the background, one at a time per profile.
func (s *Service) OnProgress(ev library.EpisodeProgressEvent) {
	pid := ev.ProfileID
	if pid <= 0 || s.d.Disabled || s.d.Finder == nil {
		return
	}
	ctx := s.d.ProfileContext(s.ctx, pid)
	if s.d.Settings != nil && !s.d.Settings.Enabled(ctx, pid) {
		s.mu.Lock()
		delete(s.entries, pid)
		s.mu.Unlock()
		return
	}
	p := domain.PrepareProgress{MediaID: ev.MediaID, Episode: ev.Episode, Position: ev.Position, Duration: ev.Duration}

	s.mu.Lock()
	if s.busy[pid] {
		s.mu.Unlock()
		return
	}
	// The settings are read only when they matter (a preparation to check, or one to make).
	needsKey := s.entries[pid] != nil || p.Fraction() >= domain.PrepareSearchFraction
	s.mu.Unlock()
	key := ""
	if needsKey {
		key = s.key(ctx)
	}

	s.mu.Lock()
	if s.busy[pid] {
		s.mu.Unlock()
		return
	}
	step := domain.NextPrepareStep(s.current(pid), p, s.d.Clock.Now(), key)
	if step.Discard {
		delete(s.entries, pid)
	}
	if !step.Search && !step.Add {
		s.mu.Unlock()
		return
	}
	var pick Pick
	if step.Add {
		pick = s.entries[pid].pick
	}
	s.busy[pid] = true
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(s.busy, pid)
			s.mu.Unlock()
		}()
		defer util.HandlePanicInModuleThen("playback/preparenext", func() {})
		if step.Search {
			s.search(ctx, pid, p, key)
			return
		}
		s.add(ctx, pid, p.MediaID, p.Episode+1, pick)
	}()
}

// search chooses the release of the episode after p's, once, and keeps the result (an empty or
// failed search too, so it isn't repeated).
func (s *Service) search(ctx context.Context, pid int64, p domain.PrepareProgress, key string) {
	next := domain.PreparedNext{MediaID: p.MediaID, Episode: p.Episode + 1, At: s.d.Clock.Now(), SettingsKey: key}
	var pick Pick
	defer func() { s.store(pid, next, pick) }()

	if s.d.Catalog != nil {
		total, airing, err := s.d.Catalog.NextEpisode(ctx, p.MediaID, p.Episode)
		if err != nil {
			s.debug(err, pid, "could not read the anime's episodes")
			return
		}
		switch domain.NextEpisodeOf(p.Episode, total, airing) {
		case domain.NextEpisodeNone:
			return
		case domain.NextEpisodeNotAired:
			next.NotAired = true
			s.publish(playback.NextEpisodeEvent{ProfileID: pid, MediaID: p.MediaID, Episode: next.Episode, NotAired: true})
			return
		}
	}
	found, err := s.d.Finder.PickRelease(ctx, p.MediaID, next.Episode)
	if err != nil || !found.Found {
		s.debug(err, pid, "no release chosen for the next episode")
		return
	}
	pick = found
	next.Found, next.Cached = true, found.Cached
	if domain.ShouldAddAfterSearch(p.Fraction()) {
		next.AddTried = true
		if !s.addNow(ctx, pid, p.MediaID, next.Episode, found) {
			next.Skipped = true
		}
	}
}

// add adds the kept release to the debrid service near the end of the episode (85 % or the
// credits), cached or not.
func (s *Service) add(ctx context.Context, pid int64, mediaID, episode int, pick Pick) {
	ok := s.addNow(ctx, pid, mediaID, episode, pick)
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.entries[pid]; e != nil && e.next.MediaID == mediaID && e.next.Episode == episode {
		e.next.AddTried = true
		e.next.Skipped = !ok
	}
}

// addNow adds the release and, when it worked, tells the other modules (the subtitle
// translation prepares that same file). A refusal for lack of room in the debrid account (slots,
// active torrents, rate limit) drops the preparation quietly: one log line, nothing for the
// user, and Next searches as usual. Other failures keep the choice (the start adds it again).
func (s *Service) addNow(ctx context.Context, pid int64, mediaID, episode int, pick Pick) bool {
	if s.d.Adder != nil {
		if err := s.d.Adder.AddRelease(ctx, pick); err != nil {
			if IsCapacityError(err) {
				if s.d.Logger != nil {
					s.d.Logger.Info().Int64("profileId", pid).Int("mediaId", mediaID).Int("episode", episode).
						Msg("preparenext: the debrid account has no room now; the next episode will be searched when it starts")
				}
				return false
			}
			s.debug(err, pid, "could not add the next episode's release")
		}
	}
	s.publish(playback.NextEpisodeEvent{
		ProfileID: pid, MediaID: mediaID, Episode: episode, Cached: pick.Cached,
		Provider: pick.ProviderID, InfoHash: pick.InfoHash, FileID: pick.FileID, FilePath: pick.FilePath,
	})
	return true
}

// IsCapacityError reports whether a debrid service refused an add for lack of room: a rate limit
// (429, RATE_LIMIT_EXCEEDED), no free slot, or too many active torrents (TorBox's plans limit
// all three).
func IsCapacityError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, debrid.ErrRateLimited) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{"429", "rate_limit", "rate limit", "too many", "active_limit", "active limit", "slot", "limit exceeded"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

func (s *Service) store(pid int64, next domain.PreparedNext, pick Pick) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[pid] = &entry{next: next, pick: pick}
}

// Take gives a stream start of the profile in ctx the release prepared for mediaID's episode, if
// it is still good (same anime and episode, same settings, under an hour old, not used). It is
// used once.
func (s *Service) Take(ctx context.Context, mediaID, episode int) (Pick, bool) {
	pid := profiles.IDFromContext(ctx)
	if pid <= 0 {
		return Pick{}, false
	}
	now := s.d.Clock.Now()
	s.mu.Lock()
	e := s.entries[pid]
	if e == nil || !e.next.UsableFor(mediaID, episode, e.next.SettingsKey, now) {
		s.mu.Unlock()
		return Pick{}, false
	}
	s.mu.Unlock()
	key := s.key(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries[pid] != e || !e.next.UsableFor(mediaID, episode, key, s.d.Clock.Now()) {
		return Pick{}, false
	}
	e.next.Used = true
	return e.pick, true
}

func (s *Service) publish(ev playback.NextEpisodeEvent) {
	if s.d.Publish != nil {
		s.d.Publish(ev)
	}
}

func (s *Service) debug(err error, pid int64, msg string) {
	if s.d.Logger == nil {
		return
	}
	s.d.Logger.Debug().Err(logging.RedactError(err)).Int64("profileId", pid).Msg("preparenext: " + msg)
}
