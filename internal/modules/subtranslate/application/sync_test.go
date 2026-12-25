package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/modules/subtranslate/domain"
)

// Adenda 4: a Spanish track 1.5 s early is corrected against the English one of the same file;
// nothing is translated.
func TestEarlySpanishTrackIsResynced(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{AutoSync: ptr(true)})
	require.NoError(t, err)
	f := file(70)
	h.ext.add(f, append(english(), domain.Track{Number: 4, Codec: domain.CodecASS, Languages: []string{"es"}}), 60)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Equal(t, subtranslate.StateHasSpanish, st.State)
	require.NotNil(t, st.Sync)
	var sync subtranslate.JobStatus
	require.Eventually(t, func() bool {
		sync = *h.svc.FileStatus(context.Background(), req(f, 1, "tv1")).Sync
		return sync.State == subtranslate.StateReady
	}, 30*time.Second, 5*time.Millisecond)
	require.NotNil(t, sync.Track)
	require.Equal(t, domain.SyncedTrackTitle(), sync.Track.Title)
	lines, err := h.svc.Lines(context.Background(), sync.JobID, 0, "source")
	require.NoError(t, err)
	require.Len(t, lines.Lines, 60)
	for _, l := range lines.Lines {
		want := float64(l.ReadOrder * 4)
		require.InDelta(t, want, l.Start, 0.3, "line %d back in time with the English one", l.ReadOrder)
		require.False(t, l.Pending)
	}
	b, _ := h.llm.Counts()
	require.Zero(t, b, "a timing correction never uses the model")
}

func TestResyncLeavesAGoodTrackAlone(t *testing.T) {
	var es, en []domain.Line
	for i := 0; i < 60; i++ {
		s := time.Duration(i) * 4 * time.Second
		en = append(en, domain.Line{ReadOrder: i, Start: s, End: s + 3*time.Second, Text: "Where were you?"})
		es = append(es, domain.Line{ReadOrder: i, Start: s, End: s + 3*time.Second, Text: "¿Dónde estabas?"})
	}
	out, report := application.Resync(domain.CodecSRT, es, domain.CodecSRT, en)
	require.Equal(t, "ok", string(report.Mode))
	require.Equal(t, es, out)
}

// Review round 2: saving the settings never writes the values fixed by the environment (the
// API key above all) into the database.
func TestEnvironmentSettingsAreNotSaved(t *testing.T) {
	h := newHarness(t)
	h.stop()
	h.svc = application.New(application.Deps{Store: h.store, Files: h.files, Extractor: h.ext, NewLLM: func(string, string) application.LLM { return h.llm },
		Prefs: h.prefs, Events: h.ev, Clock: h.clock,
		EnvSettings: func(s application.StoredSettings) (application.StoredSettings, []string) {
			s.APIKey = "from-env"
			return s, []string{"apiKey"}
		}})
	require.NoError(t, h.svc.Start(context.Background()))
	t.Cleanup(func() { h.svc.Stop(context.Background()) })
	require.True(t, h.svc.Settings().APIKeyConfigured)
	_, err := h.svc.UpdateSettings(context.Background(), subtranslate.SettingsPatch{MaxWaitSec: ptr(7)})
	require.NoError(t, err)
	saved, _, err := h.store.LoadSettings(context.Background())
	require.NoError(t, err)
	require.Empty(t, saved.APIKey)
	require.Equal(t, 7, saved.MaxWaitSec)
}

// Test connection and the live status tell a model that couldn't start from an answer that
// failed the checks; the jobs wait instead of keeping lines in English.
func TestModelThatCouldNotStartIsSaidPlainly(t *testing.T) {
	h := newHarness(t)
	h.llm.SetOnBatch(func(application.BatchRequest, map[int]string) (map[int]string, error) {
		return nil, application.ErrModelFailed
	})
	res := h.svc.TestConnection(context.Background())
	require.False(t, res.OK)
	require.Equal(t, application.MsgModelFailed, res.Error)
	require.Equal(t, application.MsgModelFailed, h.svc.Info(context.Background()).LastError)

	f := file(80)
	h.ext.add(f, english(), 12)
	st := h.svc.StreamStatus(context.Background(), req(f, 1, "tv1"))
	require.Eventually(t, func() bool { return !h.svc.Info(context.Background()).Online }, 10*time.Second, time.Millisecond)
	lines, err := h.svc.Lines(context.Background(), st.JobID, 0, "source")
	require.NoError(t, err)
	for _, l := range lines.Lines {
		require.True(t, l.Pending, "nothing was kept as a translation")
	}
	b, l := h.llm.Counts()
	require.Zero(t, l, "no line-by-line retries against a model that doesn't run")
	_ = b
	// Once it runs again, a passing test clears the message.
	h.llm.SetOnBatch(nil)
	require.True(t, h.svc.TestConnection(context.Background()).OK)
	require.Empty(t, h.svc.Info(context.Background()).LastError)
}

// A real answer that fails the checks keeps the old message.
func TestAnswerThatFailsTheChecks(t *testing.T) {
	h := newHarness(t)
	h.llm.SetOnBatch(func(r application.BatchRequest, texts map[int]string) (map[int]string, error) {
		for k := range texts {
			texts[k] = "Where were you? I waited for you at the station!"
		}
		return texts, nil
	})
	h.llm.SetOnLine(func(application.LineRequest, string) (string, error) {
		return "Where were you? I waited for you at the station!", nil
	})
	res := h.svc.TestConnection(context.Background())
	require.False(t, res.OK)
	require.Contains(t, res.Error, "did not pass the checks")
}
