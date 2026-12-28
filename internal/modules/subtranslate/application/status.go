package application

import (
	"context"
	"sort"
	"strconv"
	"time"

	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
)

// statusEvery is the most often a job's status event goes to its devices (plan §7.2).
const statusEvery = 2 * time.Second

func stateOf(s domain.JobStatus) subtranslate.State {
	switch s {
	case domain.JobQueued:
		return subtranslate.StateQueued
	case domain.JobExtracting:
		return subtranslate.StateExtracting
	case domain.JobTranslating:
		return subtranslate.StateTranslating
	case domain.JobDone:
		return subtranslate.StateReady
	case domain.JobFailed:
		return subtranslate.StateFailed
	case domain.JobCancelled:
		return subtranslate.StateCancelled
	}
	return subtranslate.StateUnknown
}

// toLine is a line for the clients (the generated track's number).
func toLine(l domain.Line, text string, pending bool) subtranslate.Line {
	out := subtranslate.Line{TrackNumber: domain.TrackNumber, ReadOrder: l.ReadOrder, Start: l.Start.Seconds(), End: l.End.Seconds(),
		Text: text, Style: l.Style, Pending: pending}
	if l.Layer != 0 || l.Name != "" || l.MarginL != 0 || l.MarginR != 0 || l.MarginV != 0 || l.Effect != "" {
		out.ASS = &subtranslate.LineASS{Layer: strconv.Itoa(l.Layer), Name: l.Name, MarginL: strconv.Itoa(l.MarginL),
			MarginR: strconv.Itoa(l.MarginR), MarginV: strconv.Itoa(l.MarginV), Effect: l.Effect}
	}
	return out
}

// statusLocked builds a live job's status for a device. Called with s.mu held.
func (s *Service) statusLocked(lj *liveJob, clientID string, signs domain.SignsMode) subtranslate.JobStatus {
	lines := lj.translatable(signs)
	total, done, fallback := lj.counts(lines)
	if !lj.complete && total < lj.job.LinesTotal {
		total = lj.job.LinesTotal
	}
	st := subtranslate.JobStatus{State: stateOf(lj.job.Status), JobID: lj.job.ID, Kind: lj.job.Kind, Progress: domain.Progress(done, total),
		DoneRanges: lj.doneRanges(lines), Seq: lj.seq, FallbackLines: fallback, Warning: domain.FallbackWarning(fallback, total), Error: lj.job.Error}
	if !lj.complete && st.Progress == 100 {
		st.Progress = 99
	}
	st.EtaSec = int(domain.ETA(done, total, lj.linesPerSec).Seconds())
	if v, ok := lj.viewers[clientID]; ok {
		plan := make([]domain.PlanLine, len(lines))
		doneFlags := make([]bool, len(lines))
		for i, l := range lines {
			plan[i] = domain.PlanLine{Index: i, Start: l.Start, End: l.End}
			_, doneFlags[i] = lj.done[l.ReadOrder]
		}
		if a := domain.Ahead(plan, doneFlags, v.position); a != domain.AheadInfinite {
			st.AheadSec = int(a.Seconds())
		}
	}
	st.Track = s.trackOf(lj.job, lj.codec, lj.header)
	if !s.online && lj.job.Status.Active() {
		st.State = subtranslate.StateOffline
	}
	return st
}

func (s *Service) trackOf(j Job, codec, header string) *subtranslate.Track {
	t := &subtranslate.Track{Number: domain.TrackNumber, Title: domain.TrackTitle(j.Target), Lang: j.Target, Codec: codec, SourceLang: j.SourceLang}
	if j.Kind == KindSync {
		t.Title = domain.SyncedTrackTitle()
	}
	if domain.IsASSCodec(codec) {
		t.Header = domain.TranslatedHeader(header, domain.HeaderInfo{Model: j.Model, SourceName: j.SourceLang, Date: j.CreatedAt})
	}
	return t
}

// sendStatus sends a job's status to its devices, at most every 2 s unless forced.
func (s *Service) sendStatus(lj *liveJob, force bool) {
	st, _, _ := s.current()
	s.mu.Lock()
	now := s.d.Clock.Now()
	if !force && now.Sub(lj.lastStatus) < statusEvery {
		s.mu.Unlock()
		return
	}
	lj.lastStatus = now
	type msg struct {
		client string
		status subtranslate.JobStatus
	}
	var msgs []msg
	for _, c := range lj.clients() {
		ms := s.statusLocked(lj, c, domain.SignsMode(st.Signs))
		ms.Track = nil // the track is in /status and the first answer; the event stays small
		msgs = append(msgs, msg{c, ms})
	}
	s.mu.Unlock()
	for _, m := range msgs {
		s.sendToWatcher(lj, m.client, subtranslate.EventStatus, m.status)
	}
}

// JobStatusFor is a job's status for a device (live or finished).
func (s *Service) JobStatusFor(ctx context.Context, jobID, clientID string) (subtranslate.JobStatus, error) {
	st, _, _ := s.current()
	s.mu.Lock()
	if lj, ok := s.live[jobID]; ok {
		out := s.statusLocked(lj, clientID, domain.SignsMode(st.Signs))
		s.mu.Unlock()
		return out, nil
	}
	s.mu.Unlock()
	j, err := s.d.Store.GetJob(ctx, jobID)
	if err != nil {
		return subtranslate.JobStatus{}, err
	}
	return s.storedStatus(ctx, j), nil
}

// storedStatus is the status of a job that is not live (finished, failed or cancelled).
func (s *Service) storedStatus(ctx context.Context, j Job) subtranslate.JobStatus {
	out := subtranslate.JobStatus{State: stateOf(j.Status), JobID: j.ID, Kind: j.Kind, Progress: domain.Progress(j.LinesDone, j.LinesTotal),
		FallbackLines: j.LinesFallback, Warning: domain.FallbackWarning(j.LinesFallback, j.LinesTotal), Error: j.Error}
	if j.Status != domain.JobDone {
		out.Progress = domain.Progress(j.LinesDone, j.LinesTotal)
	}
	src, ok, _ := s.d.Files.LoadSource(j.ID)
	codec, header := j.SourceCodec, ""
	if ok {
		codec, header = src.Codec, src.Header
		if j.Status == domain.JobDone {
			out.DoneRanges = [][2]float64{{0, src.Duration.Seconds()}}
		}
	}
	if parts, err := s.d.Files.LoadParts(j.ID); err == nil {
		for _, p := range parts {
			if p.Seq > out.Seq {
				out.Seq = p.Seq
			}
		}
	}
	out.Track = s.trackOf(j, codec, header)
	return out
}

// Lines returns the generated track's lines changed after seq: translated lines; the source line
// semi-transparent (Pending) where the translation isn't there yet, when gapFallback is
// "source"; signs and songs that are not translated, as they are. since 0 is the whole track.
func (s *Service) Lines(ctx context.Context, jobID string, since int64, gapFallback string) (subtranslate.Lines, error) {
	st, _, _ := s.current()
	signs := domain.SignsMode(st.Signs)
	s.mu.Lock()
	if lj, ok := s.live[jobID]; ok {
		out := subtranslate.Lines{JobID: jobID, Seq: lj.seq, Complete: lj.complete}
		for ro, l := range lj.lines {
			if lj.lineSeq[ro] <= since {
				continue
			}
			if p, ok := lj.done[ro]; ok {
				out.Lines = append(out.Lines, renderDone(lj.codec, l, p))
				continue
			}
			if !domain.Translatable(lj.codec, l, signs) {
				out.Lines = append(out.Lines, toLine(l, l.Text, false))
			} else if gapFallback != "none" {
				out.Lines = append(out.Lines, toLine(l, domain.GapLine(lj.codec, l.Text), true))
			}
		}
		lj.job.LastAccessAt = s.d.Clock.Now()
		s.mu.Unlock()
		sortLines(out.Lines)
		return out, nil
	}
	s.mu.Unlock()
	j, err := s.d.Store.GetJob(ctx, jobID)
	if err != nil {
		return subtranslate.Lines{}, err
	}
	src, ok, err := s.d.Files.LoadSource(j.ID)
	if err != nil {
		return subtranslate.Lines{}, err
	}
	parts, err := s.d.Files.LoadParts(j.ID)
	if err != nil {
		return subtranslate.Lines{}, err
	}
	done := map[int]PartLine{}
	out := subtranslate.Lines{JobID: jobID, Complete: ok && src.Complete}
	if j.Kind == KindSync {
		// A timing correction: the lines are the corrected Spanish ones, as they are.
		if j.Status != domain.JobDone {
			return out, nil // nothing yet (Seq 0)
		}
		if since == 0 {
			for _, l := range src.Lines {
				out.Lines = append(out.Lines, toLine(l, l.Text, false))
			}
		}
		out.Seq = 1
		sortLines(out.Lines)
		return out, nil
	}
	for _, p := range parts {
		done[p.ReadOrder] = p
		if p.Seq > out.Seq {
			out.Seq = p.Seq
		}
	}
	for _, l := range src.Lines {
		p, isDone := done[l.ReadOrder]
		if since > 0 && (!isDone || p.Seq <= since) {
			continue
		}
		switch {
		case isDone:
			out.Lines = append(out.Lines, renderDone(src.Codec, l, p))
		case !domain.Translatable(src.Codec, l, signs):
			out.Lines = append(out.Lines, toLine(l, l.Text, false))
		case gapFallback != "none":
			out.Lines = append(out.Lines, toLine(l, domain.GapLine(src.Codec, l.Text), true))
		}
	}
	_ = s.d.Store.TouchJob(ctx, j.ID, s.d.Clock.Now())
	sortLines(out.Lines)
	return out, nil
}

// renderDone: a translated line; a line that stayed in the source language shows the original
// semi-transparent (never a doubtful translation, A3.7).
func renderDone(codec string, l domain.Line, p PartLine) subtranslate.Line {
	if p.Fallback {
		return toLine(l, domain.GapLine(codec, l.Text), true)
	}
	return toLine(l, p.Text, false)
}

func sortLines(ls []subtranslate.Line) {
	sort.Slice(ls, func(i, j int) bool {
		if ls[i].Start != ls[j].Start {
			return ls[i].Start < ls[j].Start
		}
		return ls[i].ReadOrder < ls[j].ReadOrder
	})
}

// ResultFile returns the finished file (or, while it runs, the current state as a file).
func (s *Service) ResultFile(ctx context.Context, jobID string) ([]byte, string, error) {
	if data, ext, ok, err := s.d.Files.Result(jobID); err != nil || ok {
		return data, ext, err
	}
	st, _, _ := s.current()
	s.mu.Lock()
	lj, ok := s.live[jobID]
	if !ok {
		s.mu.Unlock()
		if _, err := s.d.Store.GetJob(ctx, jobID); err != nil {
			return nil, "", err
		}
		return nil, "", ErrNotFound
	}
	var lines []domain.Line
	for ro, l := range lj.lines {
		if p, ok := lj.done[ro]; ok {
			if p.Fallback {
				l.Text = domain.GapLine(lj.codec, l.Text)
			} else {
				l.Text = p.Text
			}
		} else if domain.Translatable(lj.codec, l, domain.SignsMode(st.Signs)) {
			l.Text = domain.GapLine(lj.codec, l.Text)
		}
		lines = append(lines, l)
	}
	codec, header, job := lj.codec, lj.header, lj.job
	s.mu.Unlock()
	if domain.IsASSCodec(codec) {
		return domain.BuildASS(domain.TranslatedHeader(header, domain.HeaderInfo{Model: job.Model, SourceName: job.SourceLang, Date: job.CreatedAt}), lines), "ass", nil
	}
	return domain.BuildSRT(lines), "srt", nil
}
