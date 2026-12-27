package application

import (
	"context"
	"strings"

	"seanime/internal/modules/subtranslate/domain"
)

// Before the ASS fix (#378), a source track whose [Events] Format had fewer than the standard
// fields was read with each line's raw fields as its text ("1,0,Default,C-Call an ambulance!"),
// and the finished translation kept them ("1,0,Predeterminado,..."). Such a finished job is stale:
// it is deleted when its file is asked for again, so a new job translates the clean lines.

// hasRawASSFields reports whether a text starts with a stored ASS line's fields: ReadOrder,
// Layer (or SSA's Marked=N, or empty), Style, then the rest.
func hasRawASSFields(text string) bool {
	parts := strings.SplitN(text, ",", 4)
	if len(parts) < 4 || !allDigits(parts[0]) {
		return false
	}
	layer := strings.TrimPrefix(parts[1], "Marked=")
	return layer == "" || allDigits(layer)
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// staleASSSample is how many of a job's first source lines are checked.
const staleASSSample = 20

// staleASSLines reports whether most of the first lines still hold their raw fields.
func staleASSLines(lines []domain.Line) bool {
	n, raw := 0, 0
	for _, l := range lines {
		if n == staleASSSample {
			break
		}
		n++
		if hasRawASSFields(l.Text) {
			raw++
		}
	}
	return n > 0 && raw*2 > n
}

// staleASSJob reports whether a finished job translated raw ASS fields (it reads its saved source
// lines once; a clean job is remembered).
func (s *Service) staleASSJob(j Job) bool {
	if j.Status != domain.JobDone || !domain.IsASSCodec(j.SourceCodec) {
		return false
	}
	s.mu.Lock()
	clean := s.cleanASSJobs[j.ID]
	s.mu.Unlock()
	if clean {
		return false
	}
	src, ok, err := s.d.Files.LoadSource(j.ID)
	if err != nil || !ok {
		return false
	}
	if staleASSLines(src.Lines) {
		return true
	}
	s.mu.Lock()
	if s.cleanASSJobs == nil {
		s.cleanASSJobs = map[string]bool{}
	}
	s.cleanASSJobs[j.ID] = true
	s.mu.Unlock()
	return false
}

// dropStaleJob deletes a stale finished job and its files.
func (s *Service) dropStaleJob(ctx context.Context, j Job) {
	if err := s.d.Store.DeleteJob(ctx, j.ID); err != nil {
		s.d.Log.Warn().Err(err).Str("job", j.ID).Msg("subtranslate: could not delete a translation of raw subtitle fields")
		return
	}
	_ = s.d.Files.Delete(j.ID)
	s.d.Log.Info().Str("job", j.ID).Msg("subtranslate: a translation made from raw subtitle fields was deleted; it is made again")
}
