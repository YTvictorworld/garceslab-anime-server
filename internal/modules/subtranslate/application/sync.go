package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/timing"
	"seanime/internal/shared/logging"
)

// presetSync is the result key's "preset" of a timing correction (no model).
const presetSync = "sync"

// StartSync corrects the timing of a file's Spanish track against another text track of the
// same file (Adenda 4): when the Spanish lines come early or late, a track "Español
// (sincronizado)" is made; when they are fine nothing is made. It needs no GPU. It runs in the
// background and returns at once with the job (or the existing one).
func (s *Service) StartSync(ctx context.Context, req subtranslate.FileRequest) (subtranslate.JobStatus, error) {
	st, _, _ := s.current()
	if !st.Enabled || !st.AutoSync {
		return subtranslate.JobStatus{State: subtranslate.StateDisabled}, ErrDisabled
	}
	file := fileOf(req)
	jobs, err := s.d.Store.JobsForFile(ctx, file.Key())
	if err != nil {
		return subtranslate.JobStatus{}, err
	}
	for _, j := range jobs {
		if j.Kind != KindSync || j.Status == domain.JobCancelled {
			continue
		}
		if j.Status == domain.JobFailed && j.Error != syncUnreadable {
			return s.retrySync(ctx, j) // a passing failure (network, debrid): try again
		}
		return s.syncStatus(j), nil
	}
	ft, err := s.d.Extractor.Tracks(ctx, file)
	if err != nil {
		return subtranslate.JobStatus{}, err
	}
	target, ref, ok := syncTracks(ft.Tracks, st.SourceLanguages)
	if !ok {
		return subtranslate.JobStatus{State: subtranslate.StateNoSource}, ErrNoSource
	}
	now := s.d.Clock.Now()
	j := Job{ID: newID(), Kind: KindSync, File: file, MediaID: req.MediaID, Episode: req.Episode, SourceTrack: target.Number, SourceUID: target.UID,
		SourceLang: "es", SourceCodec: target.Codec, Target: "es", Preset: presetSync, Status: domain.JobQueued, CreatedAt: now, UpdatedAt: now, LastAccessAt: now}
	j.ResultKey = domain.ResultKey(file.Key(), target.UID, target.Number, "es", presetSync, 1)
	stored, created, err := s.d.Store.CreateJob(ctx, j)
	if err != nil {
		return subtranslate.JobStatus{}, err
	}
	if created {
		s.mu.Lock()
		running := s.cancel != nil
		if running {
			s.wg.Add(1)
		}
		s.mu.Unlock()
		if running {
			go func() {
				defer s.wg.Done()
				s.runSync(stored, target, ref, ft)
			}()
		}
	}
	return s.syncStatus(stored), nil
}

// syncTracks picks the Spanish track to check (complete, text) and the reference: the best
// other text track by the source order.
func syncTracks(tracks []domain.Track, order []string) (target, ref domain.Track, ok bool) {
	found := false
	for _, t := range tracks {
		if domain.IsTextCodec(t.Codec) && t.HasLanguage("es") && !t.Forced && !strings.Contains(strings.ToLower(t.Name), "sign") {
			target, found = t, true
			break
		}
	}
	if !found {
		return target, ref, false
	}
	d := domain.Decide(tracks, domain.DecideOptions{TargetBase: "es", SourceOrder: order, IgnoredLabels: []string{"signs", "songs", "es-hidden"}})
	if len(d.Candidates) == 0 {
		// Decide stops at "has Spanish"; rank the others without the Spanish rule.
		var others []domain.Track
		for _, t := range tracks {
			if t.Number != target.Number && !t.HasLanguage("es") {
				others = append(others, t)
			}
		}
		d = domain.Decide(others, domain.DecideOptions{TargetBase: "es", SourceOrder: order})
	}
	if len(d.Candidates) == 0 {
		return target, ref, false
	}
	return target, d.Candidates[0], true
}

func (s *Service) syncStatus(j Job) subtranslate.JobStatus {
	out := subtranslate.JobStatus{State: stateOf(j.Status), JobID: j.ID, Kind: KindSync, Progress: domain.Progress(j.LinesDone, j.LinesTotal), Error: j.Error}
	if j.Status == domain.JobDone && j.LinesDone > 0 {
		out.Track = &subtranslate.Track{Number: domain.TrackNumber, Title: domain.SyncedTrackTitle(), Lang: "es", Codec: j.SourceCodec}
	}
	return out
}

// runSync reads both tracks, aligns the Spanish one and saves the corrected lines as the job's
// source (the clients get them through /lines like a translation).
func (s *Service) runSync(j Job, target, ref domain.Track, ft FileTracks) {
	ctx := context.Background()
	s.mu.Lock()
	cctx := s.runCtx
	s.mu.Unlock()
	if cctx == nil {
		return
	}
	read := func(track int) ([]domain.Line, error) {
		var out []domain.Line
		err := s.d.Extractor.Lines(cctx, j.File, track, -1, func(ls []domain.Line) error {
			out = append(out, ls...)
			return nil
		})
		sort.Slice(out, func(a, b int) bool { return out[a].ReadOrder < out[b].ReadOrder })
		return out, err
	}
	fail := func(err error) {
		if cctx.Err() != nil {
			return // the server stops: the job stays queued and runs again at the next start
		}
		j.Status, j.FinishedAt, j.UpdatedAt = domain.JobFailed, s.d.Clock.Now(), s.d.Clock.Now()
		j.Error = "could not read the subtitles"
		if errors.Is(err, ErrNoSubtitleIndex) || errors.Is(err, ErrUnreadable) {
			j.Error = syncUnreadable
		}
		s.d.Log.Warn().Err(logging.RedactError(err)).Str("job", j.ID).Msg("subtranslate: timing check failed")
		s.saveSync(ctx, j)
	}
	spanish, err := read(target.Number)
	if err != nil {
		fail(err)
		return
	}
	reference, err := read(ref.Number)
	if err != nil {
		fail(err)
		return
	}
	corrected, report := Resync(target.Codec, spanish, ref.Codec, reference)
	now := s.d.Clock.Now()
	j.LinesTotal, j.UpdatedAt, j.FinishedAt, j.Status = len(spanish), now, now, domain.JobDone
	j.Model = fmt.Sprintf("%s, median %+.1f s, %d lines", report.Mode, report.Median.Seconds(), report.Corrected)
	if report.Mode == timing.ModeConstant || report.Mode == timing.ModePiecewise {
		j.LinesDone = report.Corrected
		src := SourceData{Codec: target.Codec, Header: ft.Headers[target.Number], Lines: corrected, Duration: ft.Duration, Complete: true}
		if err := s.d.Files.SaveSource(j.ID, src); err != nil {
			fail(err)
			return
		}
		var data []byte
		ext := "srt"
		if domain.IsASSCodec(target.Codec) {
			data, ext = domain.BuildASS(src.Header, corrected), "ass"
		} else {
			data = domain.BuildSRT(corrected)
		}
		_ = s.d.Files.SaveResult(j.ID, ext, data)
	} else {
		j.Error = "the Spanish subtitles are already in time"
		if report.Mode == timing.ModeNone {
			j.Error = "not enough lines to compare"
		}
	}
	if !s.saveSync(ctx, j) {
		_ = s.d.Files.Delete(j.ID) // cancelled or deleted meanwhile
		return
	}
	s.d.Log.Info().Str("job", j.ID).Str("mode", string(report.Mode)).Int("corrected", report.Corrected).
		Float64("outsideBefore", report.OutsidePct).Float64("outsideAfter", report.AfterOutsidePct).Msg("subtranslate: timing check finished")
}

// syncUnreadable is the error of a timing correction that can't be read (not retried).
const syncUnreadable = "this file's subtitles can't be read"

// saveSync saves a timing correction's final state unless it was cancelled or deleted
// meanwhile (false then).
func (s *Service) saveSync(ctx context.Context, j Job) bool {
	cur, err := s.d.Store.GetJob(ctx, j.ID)
	if err != nil || cur.Status == domain.JobCancelled {
		return false
	}
	return s.d.Store.UpdateJob(ctx, j) == nil
}

// retrySync runs a timing correction again from the start.
func (s *Service) retrySync(ctx context.Context, j Job) (subtranslate.JobStatus, error) {
	now := s.d.Clock.Now()
	j.Status, j.Error, j.FinishedAt, j.UpdatedAt, j.Attempts = domain.JobQueued, "", time.Time{}, now, j.Attempts+1
	if err := s.d.Store.UpdateJob(ctx, j); err != nil {
		return subtranslate.JobStatus{}, err
	}
	s.mu.Lock()
	running := s.cancel != nil
	if running {
		s.wg.Add(1)
	}
	s.mu.Unlock()
	if running {
		go func() { defer s.wg.Done(); s.restartSync(j) }()
	}
	return s.syncStatus(j), nil
}

// restartSync reads the file's tracks again and runs a timing correction.
func (s *Service) restartSync(j Job) {
	s.mu.Lock()
	ctx := s.runCtx
	st := s.settings
	s.mu.Unlock()
	if ctx == nil {
		return
	}
	ft, err := s.d.Extractor.Tracks(ctx, j.File)
	if err != nil {
		if ctx.Err() == nil {
			j.Status, j.Error, j.FinishedAt = domain.JobFailed, "could not read the subtitles", s.d.Clock.Now()
			if errors.Is(err, ErrUnreadable) {
				j.Error = syncUnreadable
			}
			s.saveSync(context.Background(), j)
		}
		return
	}
	target, ref, ok := syncTracks(ft.Tracks, st.SourceLanguages)
	if !ok {
		j.Status, j.Error, j.FinishedAt = domain.JobFailed, syncUnreadable, s.d.Clock.Now()
		s.saveSync(context.Background(), j)
		return
	}
	s.runSync(j, target, ref, ft)
}

// Resync aligns a Spanish track's lines with a reference track and returns the lines with the
// corrected times (same order, same text) and the report.
func Resync(codec string, lines []domain.Line, refCodec string, ref []domain.Line) ([]domain.Line, timing.Report) {
	toCues := func(c string, ls []domain.Line) []timing.Cue {
		out := make([]timing.Cue, len(ls))
		for i, l := range ls {
			out[i] = timing.Cue{Start: l.Start, End: l.End, Text: domain.PlainText(c, l.Text)}
		}
		return out
	}
	// Only dialogue takes part: signs and songs follow the picture, not the voice.
	var idx []int
	var dialogue []domain.Line
	for i, l := range lines {
		if domain.Classify(codec, l) == domain.KindDialogue {
			idx = append(idx, i)
			dialogue = append(dialogue, l)
		}
	}
	var refDialogue []domain.Line
	for _, l := range ref {
		if domain.Classify(refCodec, l) == domain.KindDialogue {
			refDialogue = append(refDialogue, l)
		}
	}
	cues, report := timing.Align(toCues(codec, dialogue), toCues(refCodec, refDialogue), timing.Options{})
	out := append([]domain.Line(nil), lines...)
	for k, i := range idx {
		out[i].Start, out[i].End = cues[k].Start, cues[k].End
	}
	return out, report
}

// syncFor is the timing-corrected track of a file, if one was made.
func (s *Service) syncFor(ctx context.Context, req subtranslate.FileRequest) *subtranslate.JobStatus {
	jobs, err := s.d.Store.JobsForFile(ctx, fileOf(req).Key())
	if err != nil {
		return nil
	}
	for _, j := range jobs {
		if j.Kind == KindSync && j.Status != domain.JobCancelled {
			st := s.syncStatus(j)
			return &st
		}
	}
	return nil
}
