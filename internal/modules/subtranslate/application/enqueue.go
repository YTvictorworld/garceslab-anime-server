package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/lang"
	"seanime/internal/modules/subtranslate/domain/translate"
	"seanime/internal/shared/logging"
)

// Errors of Enqueue (the API answers 409 and 422).
var (
	ErrHasSpanish = errors.New("the file already has Spanish subtitles")
	ErrNoSource   = errors.New("the file has no text subtitles to translate from")
	ErrOffline    = errors.New("the translation server is not available")
	ErrTooMany    = errors.New("too many translations at once; try again in a moment")
)

// EnqueueInput is a request for a translation.
type EnqueueInput struct {
	subtranslate.FileRequest
	Reason domain.Reason
	// Preset and Target override the profile's (empty: the profile's).
	Preset string
	Target string
}

func (s *Service) prefsFor(ctx context.Context, profileID int64) ProfilePrefs {
	st, _, _ := s.current()
	var v PrefsValues
	if s.d.Prefs != nil && profileID != 0 {
		if pv, err := s.d.Prefs.Prefs(ctx, profileID); err == nil {
			v = pv
		}
	}
	return ResolvePrefs(v, st)
}

// StreamStatus implements subtranslate.Service: called when a stream link is ready. With the
// profile's automatic translation on it starts (or joins) the job; off, it only reports an
// existing one, so the track can still be chosen (A3.2).
func (s *Service) StreamStatus(ctx context.Context, req subtranslate.FileRequest) subtranslate.JobStatus {
	prefs := s.prefsFor(ctx, req.ProfileID)
	st, _, online := s.current()
	base := subtranslate.JobStatus{AutoTranslate: prefs.AutoTranslate, MaxWaitSec: st.MaxWaitSec, GapFallback: prefs.GapFallback}
	if !st.Enabled {
		base.State = subtranslate.StateDisabled
		return base
	}
	reason := domain.ReasonPlaying
	if !prefs.AutoTranslate {
		if j, ok := s.existingJob(ctx, req, prefs); ok {
			out := s.joinJob(ctx, j, req, domain.ReasonPlaying, true)
			return merge(base, out)
		}
		base.State = subtranslate.StateNone
		return base
	}
	if !online {
		if j, ok := s.existingJob(ctx, req, prefs); ok {
			return merge(base, s.joinJob(ctx, j, req, reason, true))
		}
		base.State = subtranslate.StateOffline
		return base
	}
	out, err := s.Enqueue(ctx, EnqueueInput{FileRequest: req, Reason: reason})
	switch {
	case errors.Is(err, ErrHasSpanish):
		base.State = subtranslate.StateHasSpanish
		if st.AutoSync && prefs.AutoSync {
			if sync, err := s.StartSync(ctx, req); err == nil {
				base.Sync = &sync
			}
		}
	case errors.Is(err, ErrNoSource):
		base.State = subtranslate.StateNoSource
	case err != nil && ctx.Err() != nil:
		// The stream ended or was replaced while this was decided: nobody waits for the answer.
		base.State = subtranslate.StateUnknown
	case err != nil:
		base.State, base.Error = subtranslate.StateUnknown, "could not prepare the translation"
		s.d.Log.Warn().Err(logging.RedactError(err)).Msg("subtranslate: could not prepare a translation")
	default:
		return merge(base, out)
	}
	return base
}

// fileOf is the file part of a request.
func fileOf(r subtranslate.FileRequest) domain.FileRef {
	return domain.FileRef{Provider: r.Provider, InfoHash: r.InfoHash, FileID: r.FileID, FilePath: r.FilePath}
}

func merge(base, job subtranslate.JobStatus) subtranslate.JobStatus {
	job.AutoTranslate, job.MaxWaitSec, job.GapFallback = base.AutoTranslate, base.MaxWaitSec, base.GapFallback
	return job
}

// existingJob finds a job of the file for the profile's variant and preset (any source track),
// a finished one included.
func (s *Service) existingJob(ctx context.Context, req subtranslate.FileRequest, prefs ProfilePrefs) (Job, bool) {
	jobs, err := s.d.Store.JobsForFile(ctx, fileOf(req).Key())
	if err != nil {
		return Job{}, false
	}
	var fallback *Job
	for i, j := range jobs {
		if j.Kind != KindTranslate || !strings.EqualFold(j.Target, prefs.Target) || j.Status == domain.JobCancelled || j.Status == domain.JobFailed {
			continue
		}
		if s.staleASSJob(j) {
			s.dropStaleJob(ctx, j) // made from raw ASS fields before #378: translated again
			continue
		}
		if j.Preset == prefs.Preset && j.PromptVersion == translate.PromptVersion {
			return j, true
		}
		if j.Status == domain.JobDone && fallback == nil {
			fallback = &jobs[i] // another preset's finished result serves meanwhile
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return Job{}, false
}

// Enqueue decides and creates (or joins) a job: the Spanish rule, the source track, the result
// key; two profiles asking for the same thing share the job (A3.11).
func (s *Service) Enqueue(ctx context.Context, in EnqueueInput) (subtranslate.JobStatus, error) {
	st, _, online := s.current()
	if !st.Enabled {
		return subtranslate.JobStatus{State: subtranslate.StateDisabled}, ErrDisabled
	}
	if !online {
		return subtranslate.JobStatus{State: subtranslate.StateOffline}, ErrOffline
	}
	prefs := s.prefsFor(ctx, in.ProfileID)
	if in.Target != "" {
		prefs.Target = in.Target
	}
	if in.Preset != "" {
		prefs.Preset = in.Preset
	}
	if j, ok := s.existingJob(ctx, in.FileRequest, prefs); ok && (in.Preset == "" || j.Preset == in.Preset) {
		return s.joinJob(ctx, j, in.FileRequest, in.Reason, in.Reason == domain.ReasonPlaying), nil
	}
	file := fileOf(in.FileRequest)
	opts := domain.DecideOptions{TargetBase: lang.BaseKey(prefs.Target), SourceOrder: st.SourceLanguages, IgnoredLabels: prefs.IgnoredLabels}
	if len(opts.IgnoredLabels) == 0 {
		opts.IgnoredLabels = nil
	}
	// The release's track probe usually knows the tracks already: "has Spanish" needs no read.
	if s.d.Quick != nil {
		if tracks, ok := s.d.Quick.CachedTracks(ctx, file); ok {
			if d := domain.Decide(tracks, opts); d.State == domain.DecisionHasTarget {
				return subtranslate.JobStatus{State: subtranslate.StateHasSpanish}, ErrHasSpanish
			} else if d.State == domain.DecisionNoSource {
				return subtranslate.JobStatus{State: subtranslate.StateNoSource}, ErrNoSource
			}
		}
	}
	ft, err := s.fileTracks(ctx, file)
	if err != nil {
		return subtranslate.JobStatus{State: subtranslate.StateUnknown}, fmt.Errorf("reading the file's tracks: %w", err)
	}
	d := domain.Decide(ft.Tracks, opts)
	switch d.State {
	case domain.DecisionHasTarget:
		return subtranslate.JobStatus{State: subtranslate.StateHasSpanish}, ErrHasSpanish
	case domain.DecisionNoSource:
		return subtranslate.JobStatus{State: subtranslate.StateNoSource}, ErrNoSource
	}
	s.mu.Lock()
	live := 0
	for _, lj := range s.live {
		if lj.priority(s.d.Clock.Now()) == domain.PriorityWatching {
			live++
		}
	}
	s.mu.Unlock()
	if in.Reason == domain.ReasonPlaying && live >= st.MaxLiveJobs {
		return subtranslate.JobStatus{State: subtranslate.StateQueued}, ErrTooMany
	}
	src := d.Source
	srcLang := "en"
	if len(src.Languages) > 0 {
		srcLang = src.Languages[0]
	}
	now := s.d.Clock.Now()
	j := Job{ID: newID(), Kind: KindTranslate, File: file, MediaID: in.MediaID, Episode: in.Episode, SourceTrack: src.Number,
		SourceUID: src.UID, SourceLang: srcLang, SourceCodec: src.Codec, Target: prefs.Target, Preset: prefs.Preset,
		Model: st.ModelFor(prefs.Preset), PromptVersion: translate.PromptVersion, Status: domain.JobQueued,
		Watched: in.Reason == domain.ReasonPlaying, CreatedAt: now, UpdatedAt: now, LastAccessAt: now}
	j.ResultKey = domain.ResultKey(file.Key(), src.UID, src.Number, j.Target, j.Preset, j.PromptVersion)
	stored, created, err := s.d.Store.CreateJob(ctx, j)
	if err != nil {
		return subtranslate.JobStatus{}, err
	}
	// The live job, with the header just read. Also for a request at the same moment that found
	// the job created by another (created false): it read the same header (the shared read), and
	// the job may not be live yet; loaded without the header, its extraction read it again (CI:
	// two reads for one file). Whichever request comes first puts it.
	if created || (stored.Status.Active() && stored.Kind == KindTranslate && stored.LinesDone == 0) {
		// The row CreateJob read may be stale (the job cancelled, failed or finished since): a job
		// marked ended is never made live again from it (#376 review).
		s.mu.Lock()
		_, ended := s.ended[stored.ID]
		if _, ok := s.live[stored.ID]; !ok && !ended {
			lj := newLiveJob(stored, now)
			lj.codec, lj.header, lj.chapters, lj.duration = src.Codec, ft.Headers[src.Number], ft.Chapters, ft.Duration
			lj.headers, lj.candidates, lj.headerLoaded = ft.Headers, d.Candidates[1:], true
			s.live[stored.ID] = lj
		}
		s.mu.Unlock() // an ended job is shown with its final state by joinJob
	}
	if created {
		s.d.Log.Info().Str("job", stored.ID).Int("media", in.MediaID).Int("episode", in.Episode).Str("source", srcLang).
			Str("codec", src.Codec).Str("preset", j.Preset).Str("reason", string(in.Reason)).Msg("subtranslate: translation queued")
	}
	return s.joinJob(ctx, stored, in.FileRequest, in.Reason, in.Reason == domain.ReasonPlaying), nil
}

// joinJob records who waits for a job and where its device starts (W0 at the real start: the
// resume position, else after the opening when the profile skips it, A3.1).
func (s *Service) joinJob(ctx context.Context, j Job, req subtranslate.FileRequest, reason domain.Reason, watching bool) subtranslate.JobStatus {
	if watching && ctx.Err() != nil {
		// The device's stream ended or was replaced while this was being decided: it doesn't
		// watch this file any more, and must not leave the file it watches now.
		return subtranslate.JobStatus{State: stateOf(j.Status), JobID: j.ID, Kind: j.Kind}
	}
	now := s.d.Clock.Now()
	pos := s.startPosition(ctx, req, j)
	r := JobRequest{JobID: j.ID, ProfileID: req.ProfileID, ClientID: req.ClientID, Reason: reason, Position: pos, Watching: watching, UpdatedAt: now}
	if watching && ctx.Err() != nil {
		// Checked again right before the writes: startPosition may have taken a while.
		return subtranslate.JobStatus{State: stateOf(j.Status), JobID: j.ID, Kind: j.Kind}
	}
	if watching && req.ClientID != "" {
		// One file at a time per device: its requests of other jobs stop watching (also after a
		// restart), and this one watches.
		_ = s.d.Store.StopWatching(ctx, req.ClientID)
	}
	if err := s.d.Store.PutRequest(ctx, r); err != nil {
		s.d.Log.Warn().Err(err).Msg("subtranslate: could not record a request")
	}
	st, _, _ := s.current()
	s.mu.Lock()
	_, ok := s.live[j.ID]
	if final, ended := s.ended[j.ID]; !ok && ended && j.Status.Active() {
		// Ended (cancelled, failed, done) but the row read is older than that: its final state
		// may still be on its way to the database. Shown as that, never made live again.
		j.Status = final
	}
	s.mu.Unlock()
	if !ok && j.Status.Active() && j.Kind == KindTranslate {
		// Active in the database but not live (it shouldn't happen): load what it has done.
		loaded := s.loadLiveJob(ctx, j)
		s.mu.Lock()
		_, isLive := s.live[j.ID]
		if _, ended := s.ended[j.ID]; !isLive && !ended {
			s.live[j.ID] = loaded
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	lj, ok := s.live[j.ID]
	if ok && watching && ctx.Err() != nil {
		// Replaced meanwhile (checked again under the lock: the newer stream's own join comes
		// after the cancel, so it is the one that stays).
		s.mu.Unlock()
		return subtranslate.JobStatus{State: stateOf(j.Status), JobID: j.ID, Kind: j.Kind}
	}
	if ok {
		lj.reasons[reason] = true
		v := lj.viewers[req.ClientID]
		if v == nil {
			v = &liveViewer{profileID: req.ProfileID}
			lj.viewers[req.ClientID] = v
		}
		v.position, v.watching, v.updated = pos, watching, now
		if watching && !lj.job.Watched {
			lj.job.Watched = true
		}
		if watching {
			s.leaveOtherJobsLocked(req.ClientID, lj.job.ID)
		}
		out := s.statusLocked(lj, req.ClientID, domain.SignsMode(st.Signs))
		s.mu.Unlock()
		s.poke()
		return out
	}
	s.mu.Unlock()
	return s.storedStatus(ctx, j)
}

func (s *Service) startPosition(ctx context.Context, req subtranslate.FileRequest, j Job) time.Duration {
	if req.Position > 0 {
		return time.Duration(req.Position * float64(time.Second))
	}
	if req.Position == 0 {
		return 0
	}
	if s.d.Resume != nil && req.ProfileID != 0 {
		if p := s.d.Resume.ResumePosition(ctx, req.ProfileID, j.MediaID, j.Episode); p > 0 {
			return p
		}
	}
	prefs := s.prefsFor(ctx, req.ProfileID)
	if prefs.AutoSkipOpening && s.d.Opening != nil {
		s.mu.Lock()
		var chapters []Chapter
		if lj, ok := s.live[j.ID]; ok {
			chapters = lj.chapters
		}
		s.mu.Unlock()
		if end := s.d.Opening.OpeningEnd(ctx, j.MediaID, j.Episode, chapters); end > 0 {
			return end
		}
	}
	return 0
}

// Prefetch implements subtranslate.Service: prepare the next episode (Adenda 6, priority
// "prefetch"). The profile's automatic translation must be on.
func (s *Service) Prefetch(ctx context.Context, req subtranslate.FileRequest) (subtranslate.JobStatus, error) {
	st, _, _ := s.current()
	if !st.PrepareNext {
		return subtranslate.JobStatus{State: subtranslate.StateDisabled}, ErrDisabled
	}
	if !s.prefsFor(ctx, req.ProfileID).AutoTranslate {
		return subtranslate.JobStatus{State: subtranslate.StateNone}, nil
	}
	req.Position = 0
	return s.Enqueue(ctx, EnqueueInput{FileRequest: req, Reason: domain.ReasonPrefetch})
}

// UpdatePosition records a device's position (every 15 s, and on seeks); a seek to a part that
// is not translated makes it urgent and may cancel chunks that no longer matter.
func (s *Service) UpdatePosition(jobID, clientID string, profileID int64, position time.Duration, paused bool) error {
	now := s.d.Clock.Now()
	s.mu.Lock()
	lj, ok := s.live[jobID]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	v := lj.viewers[clientID]
	if v == nil {
		v = &liveViewer{profileID: profileID}
		lj.viewers[clientID] = v
	}
	jumped := v.position-position > 20*time.Second || position-v.position > 20*time.Second
	v.position, v.paused, v.watching, v.updated = position, paused, true, now
	s.leaveOtherJobsLocked(clientID, jobID)
	if jumped {
		lj.seekAt = now
	}
	s.mu.Unlock()
	_ = s.d.Store.PutRequest(context.Background(), JobRequest{JobID: jobID, ProfileID: profileID, ClientID: clientID,
		Reason: domain.ReasonPlaying, Position: position, Paused: paused, Watching: true, UpdatedAt: now})
	s.poke()
	return nil
}

// UpdateEpisodePosition records a profile's position from the continuity updates (the
// library's progress event) on the live jobs of that episode.
func (s *Service) UpdateEpisodePosition(profileID int64, mediaID, episode int, position time.Duration) {
	now := s.d.Clock.Now()
	s.mu.Lock()
	for _, lj := range s.live {
		if lj.job.MediaID != mediaID || lj.job.Episode != episode {
			continue
		}
		for _, v := range lj.viewers {
			if v.profileID == profileID && v.watching {
				v.position, v.updated = position, now
			}
		}
	}
	s.mu.Unlock()
	s.poke()
}

// leaveOtherJobsLocked drops a device from every live job but keep: it watches that one now, and
// one device watches one file at a time (a release switched, another episode started). It stays
// watching the others otherwise, and keeps getting their events. Called with s.mu held.
func (s *Service) leaveOtherJobsLocked(clientID, keep string) {
	if clientID == "" {
		return
	}
	for id, lj := range s.live {
		if id != keep {
			delete(lj.viewers, clientID)
		}
	}
}

// StopWatching marks a device as gone (it left the player or disconnected): its jobs drop to
// "finish in the background" (Adenda 2: they still finish).
func (s *Service) StopWatching(clientID string) {
	if clientID == "" {
		return
	}
	s.mu.Lock()
	for _, lj := range s.live {
		if v, ok := lj.viewers[clientID]; ok {
			v.watching = false
		}
	}
	s.mu.Unlock()
	_ = s.d.Store.StopWatching(context.Background(), clientID)
	s.poke()
}

// Cancel stops a job (the only way: a manual cancel from the web). Translated lines stay.
func (s *Service) Cancel(ctx context.Context, jobID string) error {
	j, err := s.d.Store.GetJob(ctx, jobID)
	if err != nil {
		return err
	}
	now := s.d.Clock.Now()
	s.mu.Lock()
	lj, ok := s.live[jobID]
	if ok {
		for _, c := range lj.chunks {
			c.cancel()
		}
		if lj.extractCancel != nil {
			lj.extractCancel()
		}
		delete(s.live, jobID)
		lj.job.Status, lj.job.FinishedAt, lj.job.UpdatedAt = domain.JobCancelled, now, now
	}
	s.ended[jobID] = domain.JobCancelled // before "cancelled" reaches the database (see Service.ended)
	s.mu.Unlock()
	if ok {
		s.persist(lj)
		return nil
	}
	if !j.Status.Active() {
		return nil
	}
	j.Status, j.FinishedAt, j.UpdatedAt = domain.JobCancelled, now, now
	return s.d.Store.UpdateJob(ctx, j)
}

// Retry starts a failed, cancelled or finished job again (optionally with another preset, which
// is another job).
func (s *Service) Retry(ctx context.Context, jobID, preset string, profileID int64) (subtranslate.JobStatus, error) {
	j, err := s.d.Store.GetJob(ctx, jobID)
	if err != nil {
		return subtranslate.JobStatus{}, err
	}
	if preset != "" && preset != j.Preset {
		if _, err := translate.PresetByName(preset); err != nil {
			return subtranslate.JobStatus{}, err
		}
		req := subtranslate.FileRequest{ProfileID: profileID, Provider: j.File.Provider, InfoHash: j.File.InfoHash, FileID: j.File.FileID,
			FilePath: j.File.FilePath, MediaID: j.MediaID, Episode: j.Episode, Position: -1}
		return s.Enqueue(ctx, EnqueueInput{FileRequest: req, Reason: domain.ReasonManual, Preset: preset, Target: j.Target})
	}
	if j.Kind == KindSync {
		return s.retrySync(ctx, j)
	}
	if j.Status.Active() {
		return s.JobStatusFor(ctx, jobID, "")
	}
	if j.Status == domain.JobDone && j.LinesFallback == 0 {
		return s.storedStatus(ctx, j), nil
	}
	// Lines that fell back are translated again; the others are kept.
	now := s.d.Clock.Now()
	j.Status, j.Error, j.FinishedAt, j.Attempts, j.UpdatedAt = domain.JobQueued, "", time.Time{}, j.Attempts+1, now
	if err := s.d.Store.UpdateJob(ctx, j); err != nil {
		return subtranslate.JobStatus{}, err
	}
	lj := s.loadLiveJob(ctx, j)
	for ro, p := range lj.done {
		if p.Fallback {
			delete(lj.done, ro) // translated again
		}
	}
	lj.reasons[domain.ReasonManual] = true
	s.mu.Lock()
	delete(s.ended, j.ID) // started again
	s.live[j.ID] = lj
	s.mu.Unlock()
	s.poke()
	return s.JobStatusFor(ctx, jobID, "")
}

// Delete removes a job and its files (manual deletion from the web).
func (s *Service) Delete(ctx context.Context, jobID string) error {
	if err := s.Cancel(ctx, jobID); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err := s.d.Files.Delete(jobID); err != nil {
		return err
	}
	return s.d.Store.DeleteJob(ctx, jobID)
}

// ListJobs is the web's job list.
func (s *Service) ListJobs(ctx context.Context, f JobFilter) ([]subtranslate.Job, error) {
	jobs, err := s.d.Store.ListJobs(ctx, f)
	if err != nil {
		return nil, err
	}
	now := s.d.Clock.Now()
	out := make([]subtranslate.Job, 0, len(jobs))
	for _, j := range jobs {
		prio := -1
		s.mu.Lock()
		if lj, ok := s.live[j.ID]; ok {
			j = lj.job
			prio = int(lj.priority(now))
		}
		s.mu.Unlock()
		out = append(out, subtranslate.Job{ID: j.ID, Kind: j.Kind, MediaID: j.MediaID, Episode: j.Episode, SourceLang: j.SourceLang,
			SourceCodec: j.SourceCodec, Target: j.Target, Preset: j.Preset, Model: j.Model, Status: string(j.Status), Priority: prio,
			Progress: domain.Progress(j.LinesDone, j.LinesTotal), LinesTotal: j.LinesTotal, LinesDone: j.LinesDone,
			LinesFallback: j.LinesFallback, Warning: domain.FallbackWarning(j.LinesFallback, j.LinesTotal), Error: j.Error,
			Bytes: s.d.Files.Size(j.ID), CreatedAt: j.CreatedAt.Unix(), UpdatedAt: j.UpdatedAt.Unix(), FinishedAt: unixOr0(j.FinishedAt)})
	}
	return out, nil
}

func unixOr0(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// FileStatus answers /status for a file without creating anything.
func (s *Service) FileStatus(ctx context.Context, req subtranslate.FileRequest) subtranslate.JobStatus {
	prefs := s.prefsFor(ctx, req.ProfileID)
	st, _, online := s.current()
	base := subtranslate.JobStatus{AutoTranslate: prefs.AutoTranslate, MaxWaitSec: st.MaxWaitSec, GapFallback: prefs.GapFallback}
	if j, ok := s.existingJob(ctx, req, prefs); ok {
		out, err := s.JobStatusFor(ctx, j.ID, req.ClientID)
		if err == nil {
			return merge(base, out)
		}
	}
	base.Sync = s.syncFor(ctx, req)
	switch {
	case !st.Enabled:
		base.State = subtranslate.StateDisabled
	case !online:
		base.State = subtranslate.StateOffline
	default:
		base.State = subtranslate.StateNone
		if s.d.Quick != nil {
			if tracks, ok := s.d.Quick.CachedTracks(ctx, fileOf(req)); ok {
				opts := domain.DecideOptions{TargetBase: lang.BaseKey(prefs.Target), SourceOrder: st.SourceLanguages, IgnoredLabels: prefs.IgnoredLabels}
				if len(opts.IgnoredLabels) == 0 {
					opts.IgnoredLabels = nil
				}
				switch domain.Decide(tracks, opts).State {
				case domain.DecisionHasTarget:
					base.State = subtranslate.StateHasSpanish
				case domain.DecisionNoSource:
					base.State = subtranslate.StateNoSource
				}
			}
		}
	}
	return base
}

// ApplyRetention deletes what the retention settings say (nothing by default).
func (s *Service) ApplyRetention(ctx context.Context) (int, error) {
	st, _, _ := s.current()
	policy := domain.RetentionPolicy{Days: st.RetentionDays, MaxBytes: int64(st.MaxSizeMB) << 20}
	if policy.Days == 0 && policy.MaxBytes == 0 {
		return 0, nil
	}
	jobs, err := s.d.Store.ListJobs(ctx, JobFilter{Statuses: []domain.JobStatus{domain.JobDone}})
	if err != nil {
		return 0, err
	}
	var items []domain.StoredResult
	s.mu.Lock()
	for _, j := range jobs {
		_, live := s.live[j.ID]
		at := j.LastAccessAt
		if at.IsZero() {
			at = j.FinishedAt
		}
		items = append(items, domain.StoredResult{JobID: j.ID, LastAccess: at, Active: live})
	}
	s.mu.Unlock()
	for i := range items {
		items[i].Bytes = s.d.Files.Size(items[i].JobID)
	}
	ids := domain.ToDelete(items, policy, s.d.Clock.Now())
	for _, id := range ids {
		if err := s.Delete(ctx, id); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// tracksReadLimit bounds one shared read of a file's tracks (the header, over Range requests).
const tracksReadLimit = 2 * time.Minute

// fileTracks reads a file's tracks once for every request that asks at the same moment (keyed by
// the file). The read itself doesn't stop when one asker gives up (another may still wait): it is
// bounded by tracksReadLimit and the service's stop; each asker stops waiting with its own context.
func (s *Service) fileTracks(ctx context.Context, file domain.FileRef) (FileTracks, error) {
	ch := s.tracksFlight.DoChan(file.Key(), func() (any, error) {
		if s.tracksRead != nil {
			s.tracksRead()
		}
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tracksReadLimit)
		defer cancel()
		s.mu.Lock()
		run := s.runCtx
		s.mu.Unlock()
		if run != nil {
			stop := context.AfterFunc(run, cancel)
			defer stop()
		}
		return s.d.Extractor.Tracks(readCtx, file)
	})
	if s.tracksJoined != nil {
		s.tracksJoined()
	}
	select {
	case <-ctx.Done():
		return FileTracks{}, ctx.Err()
	case r := <-ch:
		if r.Err != nil {
			return FileTracks{}, r.Err
		}
		return r.Val.(FileTracks), nil
	}
}
