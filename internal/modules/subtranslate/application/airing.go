package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
)

// WatchAiring registers the next episode of a releasing anime that has not aired yet, so it is
// translated as soon as a release appears (Adenda 5). Called when a profile watches the last
// aired episode (or "prepare the next episode" finds N+1 not aired). Quietly does nothing when
// the queue or the profile's automatic translation is off, the anime isn't airing, the entry
// exists, or the profile has 10 open entries.
func (s *Service) WatchAiring(ctx context.Context, profileID int64, mediaID, watchedEpisode int) (AiringEntry, bool, error) {
	st, _, _ := s.current()
	if !st.Enabled || !st.AiringQueue || s.d.Catalog == nil || profileID == 0 {
		return AiringEntry{}, false, nil
	}
	if !s.prefsFor(ctx, profileID).AutoTranslate {
		return AiringEntry{}, false, nil
	}
	info, err := s.d.Catalog.Series(ctx, mediaID)
	if err != nil {
		return AiringEntry{}, false, err
	}
	if !info.Releasing || info.NextEpisode <= 0 || info.NextAiringAt.IsZero() || info.NextEpisode != watchedEpisode+1 {
		return AiringEntry{}, false, nil
	}
	if _, err := s.d.Store.FindAiring(ctx, profileID, mediaID, info.NextEpisode); err == nil {
		return AiringEntry{}, false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return AiringEntry{}, false, err
	}
	open, err := s.d.Store.ListAiring(ctx, profileID)
	if err != nil {
		return AiringEntry{}, false, err
	}
	n := 0
	for _, e := range open {
		if e.Status.Open() {
			n++
		}
	}
	if n >= domain.MaxAiringPerProfile {
		return AiringEntry{}, false, nil
	}
	now := s.d.Clock.Now()
	next, _ := domain.NextAiringCheck(info.NextAiringAt, now)
	e, err := s.d.Store.PutAiring(ctx, AiringEntry{ProfileID: profileID, MediaID: mediaID, Episode: info.NextEpisode, AiringAt: info.NextAiringAt,
		Status: domain.AiringWaiting, NextCheckAt: next, LastReason: "not aired yet", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		return AiringEntry{}, false, err
	}
	s.d.Log.Info().Int("media", mediaID).Int("episode", e.Episode).Time("airsAt", e.AiringAt).Msg("airing watch: registered")
	return e, true, nil
}

func (s *Service) airingLoop(ctx context.Context) {
	for {
		if err := s.CheckAiring(ctx); err != nil && ctx.Err() == nil {
			s.d.Log.Warn().Err(err).Msg("airing watch: check failed")
		}
		if _, err := s.ApplyRetention(ctx); err != nil && ctx.Err() == nil {
			s.d.Log.Warn().Err(err).Msg("subtranslate: retention failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-s.d.Clock.After(domain.AiringCheckEvery):
		}
	}
}

// CheckAiring looks at the due entries (A5.3).
func (s *Service) CheckAiring(ctx context.Context) error {
	st, _, online := s.current()
	if !st.Enabled || !st.AiringQueue {
		return nil
	}
	now := s.d.Clock.Now()
	due, err := s.d.Store.AiringDue(ctx, now)
	if err != nil {
		return err
	}
	for _, e := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		e = s.checkEntry(ctx, st, online, e, now)
		e.UpdatedAt = now
		if _, err := s.d.Store.PutAiring(ctx, e); err != nil {
			return err
		}
		s.d.Log.Info().Int("media", e.MediaID).Int("episode", e.Episode).Str("status", string(e.Status)).Str("reason", e.LastReason).
			Time("next", e.NextCheckAt).Msg("airing watch: checked")
	}
	return nil
}

// CheckAiringNow runs one entry's check at once ("Check now" in the web).
func (s *Service) CheckAiringNow(ctx context.Context, id int64) (AiringEntry, error) {
	e, err := s.d.Store.GetAiring(ctx, id)
	if err != nil {
		return AiringEntry{}, err
	}
	if !e.Status.Open() {
		return e, nil
	}
	st, _, online := s.current()
	now := s.d.Clock.Now()
	e = s.checkEntry(ctx, st, online, e, now)
	e.UpdatedAt = now
	return s.d.Store.PutAiring(ctx, e)
}

// CancelAiring closes an entry.
func (s *Service) CancelAiring(ctx context.Context, id int64) error {
	e, err := s.d.Store.GetAiring(ctx, id)
	if err != nil {
		return err
	}
	if !e.Status.Open() {
		return nil
	}
	e.Status, e.LastReason, e.UpdatedAt = domain.AiringCancelled, "cancelled", s.d.Clock.Now()
	_, err = s.d.Store.PutAiring(ctx, e)
	return err
}

func (s *Service) checkEntry(ctx context.Context, st StoredSettings, online bool, e AiringEntry, now time.Time) AiringEntry {
	e.Attempts++
	if !s.prefsFor(ctx, e.ProfileID).AutoTranslate {
		e.Status, e.LastReason = domain.AiringCancelled, "automatic translation is off for the profile"
		return e
	}
	if e.Status == domain.AiringQueued && e.JobID != "" {
		j, err := s.d.Store.GetJob(ctx, e.JobID)
		switch {
		case err != nil:
			e.Status, e.JobID, e.LastReason = domain.AiringWaiting, "", "the translation was deleted"
		case j.Status == domain.JobDone:
			e.Status, e.LastReason = domain.AiringDone, "translated"
			return e
		case j.Status.Active():
			e.NextCheckAt, e.LastReason = now.Add(domain.AiringCheckEvery), "translating"
			return e
		default:
			e.Status, e.JobID, e.LastReason = domain.AiringWaiting, "", "the translation stopped: "+string(j.Status)
		}
	}
	// The airing time can move (delays, breaks).
	if info, err := s.d.Catalog.Series(ctx, e.MediaID); err == nil && info.NextEpisode == e.Episode && !info.NextAiringAt.IsZero() {
		e.AiringAt = info.NextAiringAt
	}
	next, expired := domain.NextAiringCheck(e.AiringAt, now)
	if expired {
		e.Status, e.LastReason = domain.AiringExpired, "no release 7 days after airing"
		return e
	}
	e.NextCheckAt = next
	if now.Before(e.AiringAt) {
		e.LastReason = "not aired yet"
		return e
	}
	if !online || s.d.Finder == nil {
		e.LastReason = "the translation server is not available"
		return e
	}
	if !domain.InNightWindow(now.Local(), st.NightFrom, st.NightTo) {
		e.LastReason = "outside the night window"
		return e
	}
	if !s.allowPrefetch(now) {
		e.LastReason = "too many translations ahead this hour"
		return e
	}
	pick, err := s.d.Finder.Pick(ctx, e.ProfileID, e.MediaID, e.Episode)
	if err != nil {
		e.LastReason = "the release search failed"
		return e
	}
	if !pick.Found {
		e.LastReason = "no releases yet"
		return e
	}
	if !pick.Cached {
		e.LastReason = "only releases that are not cached"
		return e
	}
	status, err := s.Enqueue(ctx, EnqueueInput{FileRequest: subtranslate.FileRequest{ProfileID: e.ProfileID, Provider: pick.File.Provider,
		InfoHash: pick.File.InfoHash, FileID: pick.File.FileID, FilePath: pick.File.FilePath, MediaID: e.MediaID, Episode: e.Episode, Position: 0},
		Reason: domain.ReasonPrefetch})
	switch {
	case errors.Is(err, ErrHasSpanish):
		e.Status, e.LastReason = domain.AiringHasSpanish, "the release has Spanish subtitles"
	case errors.Is(err, ErrNoSource):
		e.LastReason = "the release has no text subtitles"
	case err != nil:
		e.LastReason = "could not start the translation"
	default:
		s.notePrefetch(now)
		e.Status, e.JobID, e.LastReason = domain.AiringQueued, status.JobID, fmt.Sprintf("job %s queued", short(status.JobID))
		e.NextCheckAt = now.Add(domain.AiringCheckEvery)
	}
	return e
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// allowPrefetch: at most 6 jobs ahead per hour (§6.2).
func (s *Service) allowPrefetch(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, t := range s.prefetches {
		if now.Sub(t) < time.Hour {
			n++
		}
	}
	return n < domain.MaxPrefetchesPerHour
}

func (s *Service) notePrefetch(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	keep := s.prefetches[:0]
	for _, t := range s.prefetches {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	s.prefetches = append(keep, now)
}

// ListAiring is the web's airing queue (profile 0: all).
func (s *Service) ListAiring(ctx context.Context, profileID int64) ([]subtranslate.AiringEntry, error) {
	entries, err := s.d.Store.ListAiring(ctx, profileID)
	if err != nil {
		return nil, err
	}
	out := make([]subtranslate.AiringEntry, len(entries))
	for i, e := range entries {
		out[i] = toAiringView(e)
	}
	return out, nil
}

func toAiringView(e AiringEntry) subtranslate.AiringEntry {
	return subtranslate.AiringEntry{ID: e.ID, ProfileID: e.ProfileID, MediaID: e.MediaID, Episode: e.Episode, AiringAt: e.AiringAt.Unix(),
		Status: string(e.Status), Attempts: e.Attempts, NextCheckAt: unixOr0(e.NextCheckAt), LastReason: e.LastReason, JobID: e.JobID}
}

// AiringView converts an entry for the API.
func AiringView(e AiringEntry) subtranslate.AiringEntry { return toAiringView(e) }

// Glossary returns a series' glossary for the web.
func (s *Service) Glossary(ctx context.Context, mediaID int) ([]subtranslate.GlossaryEntry, error) {
	g, err := s.d.Store.Glossary(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	out := make([]subtranslate.GlossaryEntry, len(g))
	for i, e := range g {
		out[i] = subtranslate.GlossaryEntry{MediaID: e.MediaID, Source: e.Source, Target: e.Target, Kind: string(e.Kind), Origin: string(e.Origin), Locked: e.Locked, Review: e.Review}
	}
	return out, nil
}

// SaveGlossary replaces a series' glossary from the web: every entry written there is the
// user's (locked unless unticked), and it is used from the next chunk on.
func (s *Service) SaveGlossary(ctx context.Context, mediaID int, entries []subtranslate.GlossaryEntry) error {
	var g []domain.GlossaryEntry
	for _, e := range entries {
		kind := domain.GlossaryKind(e.Kind)
		switch kind {
		case domain.GlossaryName, domain.GlossaryTerm, domain.GlossaryPhrase, domain.GlossaryIdiom, domain.GlossaryDoubt:
		default:
			kind = domain.GlossaryTerm
		}
		origin := domain.GlossaryOrigin(e.Origin)
		if origin == "" || e.Locked {
			origin = domain.OriginUser
		}
		g = append(g, domain.GlossaryEntry{MediaID: mediaID, Source: e.Source, Target: e.Target, Kind: kind, Origin: origin, Locked: e.Locked, Review: e.Review})
	}
	s.glossaryMu.Lock()
	err := s.d.Store.SaveGlossary(ctx, mediaID, g)
	s.glossaryMu.Unlock()
	if err != nil {
		return err
	}
	s.mu.Lock()
	for _, lj := range s.live {
		if lj.job.MediaID == mediaID || mediaID == 0 {
			lj.translator = nil // rebuilt with the new glossary at its next chunk
			lj.glossary = nil
		}
	}
	s.mu.Unlock()
	return nil
}
