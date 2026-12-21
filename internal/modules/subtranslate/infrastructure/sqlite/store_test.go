package sqlite

import (
	"context"
	"testing"
	"time"

	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/shared/sqlitex"
)

func job(id, key string) application.Job {
	now := time.UnixMilli(1_700_000_000_000).UTC()
	return application.Job{ID: id, Kind: application.KindTranslate, ResultKey: key,
		File:    domain.FileRef{Provider: "torbox", InfoHash: "abc", FileID: "2", FilePath: "x/ep.mkv"},
		MediaID: 10, Episode: 3, SourceTrack: 4, SourceUID: 1234567890123, SourceLang: "en", SourceCodec: domain.CodecASS,
		Target: "es-419", Preset: "equilibrado", PromptVersion: 1, Status: domain.JobQueued, CreatedAt: now, UpdatedAt: now}
}

func TestJobsAndRequests(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	j, created, err := s.CreateJob(ctx, job("aa11", "k1"))
	if err != nil || !created {
		t.Fatal(err)
	}
	again, created, err := s.CreateJob(ctx, job("bb22", "k1"))
	if err != nil || created || again.ID != "aa11" {
		t.Fatalf("same result key is the same job: %v %v %+v", err, created, again)
	}
	j.Status, j.LinesDone, j.LinesTotal, j.Watched = domain.JobTranslating, 5, 10, true
	if err := s.UpdateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetJob(ctx, "aa11")
	if err != nil || got.LinesDone != 5 || !got.Watched || got.SourceUID != 1234567890123 || got.File.Key() != j.File.Key() || !got.CreatedAt.Equal(j.CreatedAt) {
		t.Fatalf("%+v %v", got, err)
	}
	byFile, _ := s.JobsForFile(ctx, j.File.Key())
	if len(byFile) != 1 {
		t.Fatal("jobs for file")
	}
	list, _ := s.ListJobs(ctx, application.JobFilter{Statuses: []domain.JobStatus{domain.JobTranslating}})
	if len(list) != 1 {
		t.Fatal("filter by status")
	}
	r := application.JobRequest{JobID: "aa11", ProfileID: 1, ClientID: "tv1", Reason: domain.ReasonPlaying, Position: 90 * time.Second, Watching: true, UpdatedAt: time.Now()}
	if err := s.PutRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.Position = 120 * time.Second
	if err := s.PutRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	reqs, _ := s.Requests(ctx, "aa11")
	if len(reqs) != 1 || reqs[0].Position != 120*time.Second || !reqs[0].Watching {
		t.Fatalf("upsert: %+v", reqs)
	}
	if err := s.StopWatching(ctx, "tv1"); err != nil {
		t.Fatal(err)
	}
	reqs, _ = s.Requests(ctx, "aa11")
	if reqs[0].Watching {
		t.Fatal("stop watching")
	}
	if err := s.DeleteJob(ctx, "aa11"); err != nil {
		t.Fatal(err)
	}
	if reqs, _ := s.Requests(ctx, "aa11"); len(reqs) != 0 {
		t.Fatal("requests go with the job")
	}
	if _, err := s.GetJob(ctx, "aa11"); err != application.ErrNotFound {
		t.Fatalf("not found: %v", err)
	}
}

func TestGlossaryMemoryAiringSettings(t *testing.T) {
	ctx := context.Background()
	s, _ := Open(ctx, "")
	defer s.Close()
	if err := s.SaveGlossary(ctx, 7, []domain.GlossaryEntry{{Source: "Asta", Target: "Asta", Kind: domain.GlossaryName, Locked: true}, {Source: "asta", Target: "dup"}}); err != nil {
		t.Fatal(err)
	}
	g, _ := s.Glossary(ctx, 7)
	if len(g) != 1 || !g[0].Locked {
		t.Fatalf("%+v", g)
	}
	if err := s.MemoryPut(ctx, 7, "es-419", "m", map[string]string{"huh": "¿Eh?"}); err != nil {
		t.Fatal(err)
	}
	if err := s.MemoryPut(ctx, 7, "es-419", "m", map[string]string{"huh": "¿Qué?"}); err != nil {
		t.Fatal(err)
	}
	m, _ := s.MemoryLookup(ctx, 7, "ES-419", []string{"huh", "other"})
	if len(m) != 1 || m["huh"] != "¿Qué?" {
		t.Fatalf("%v", m)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	e, err := s.PutAiring(ctx, application.AiringEntry{ProfileID: 1, MediaID: 7, Episode: 11, AiringAt: now, Status: domain.AiringWaiting, NextCheckAt: now, CreatedAt: now, UpdatedAt: now})
	if err != nil || e.ID == 0 {
		t.Fatal(err)
	}
	if _, err := s.PutAiring(ctx, application.AiringEntry{ProfileID: 1, MediaID: 7, Episode: 11, AiringAt: now, Status: domain.AiringWaiting, NextCheckAt: now}); err == nil {
		t.Fatal("one entry per profile, anime and episode")
	}
	due, _ := s.AiringDue(ctx, now)
	if len(due) != 1 {
		t.Fatal("due")
	}
	e.Status = domain.AiringExpired
	s.PutAiring(ctx, e)
	if due, _ := s.AiringDue(ctx, now); len(due) != 0 {
		t.Fatal("closed entries are not due")
	}
	if _, ok, _ := s.LoadSettings(ctx); ok {
		t.Fatal("no settings yet")
	}
	st := application.StoredSettings{APIKey: "k"}
	st.Enabled, st.URL = true, "http://llm:8080/v1"
	if err := s.SaveSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	got, ok, _ := s.LoadSettings(ctx)
	if !ok || got.APIKey != "k" || !got.APIKeyConfigured || got.URL != st.URL {
		t.Fatalf("%+v", got)
	}
}

func TestReopenAndMigrateTwice(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	s.CreateJob(ctx, job("cc33", "k2"))
	s.Close()
	s, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.GetJob(ctx, "cc33"); err != nil {
		t.Fatal("data survives a reopen")
	}
	v, err := sqlitex.ModuleVersion(s.db.Gorm(), "subtranslate")
	if err != nil || v != 1 {
		t.Fatalf("version %d %v", v, err)
	}
}

// GORM fills fields named CreatedAt/UpdatedAt with the current time in seconds on its own; the
// store keeps milliseconds of the service's clock, so it must not (a job's updated_at came back
// as a date in 1970).
func TestTimesAreTheServicesNotGORMs(t *testing.T) {
	ctx := context.Background()
	s, _ := Open(ctx, "")
	defer s.Close()
	j := job("dd44", "k9")
	s.CreateJob(ctx, j)
	j.UpdatedAt = time.UnixMilli(1_700_000_123_456).UTC()
	if err := s.UpdateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchJob(ctx, j.ID, time.UnixMilli(1_700_000_200_000)); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetJob(ctx, j.ID)
	if !got.UpdatedAt.Equal(j.UpdatedAt) || !got.CreatedAt.Equal(j.CreatedAt) {
		t.Fatalf("updated %v created %v", got.UpdatedAt, got.CreatedAt)
	}
}
