package host

// The automatic subtitle translation module in the server (Garceslab Anime,
// docs/features/subtitle-translation-implementation.md step 10): it is an active module, its
// routes need a profile, and the adapters host gives it read the right parts of core.App.

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"seanime/internal/core"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	continuity "seanime/internal/modules/library/contracts/continuity"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/modules/subtranslate"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSubtranslateIsAnActiveModule(t *testing.T) {
	mods := activeModules(Deps{Logger: zerolog.Nop(), DataDir: t.TempDir(), IsOffline: func() bool { return false },
		ActivePlatform: noPlatform})
	var names []string
	for _, m := range mods {
		names = append(names, m.Name())
	}
	assert.Contains(t, names, "subtranslate")
}

// Every translation route answers 401 without a profile when profiles are enforced, like the
// other per-profile routes; with one it answers.
func TestSubtranslateRoutesRequireAProfile(t *testing.T) {
	env, _ := newM2Env(t)
	m := subtranslate.New(subtranslate.Deps{Logger: zerolog.Nop(), DataDir: t.TempDir()})
	env.mountModules(m.Routes)
	require.NoError(t, m.Start(context.Background()))
	t.Cleanup(func() { _ = m.Stop(context.Background()) })
	_, tok := env.session("Ana", "web-ana")

	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/subtranslate/status"},
		{http.MethodGet, "/api/v1/subtranslate/jobs"},
		{http.MethodPost, "/api/v1/subtranslate/jobs"},
		{http.MethodGet, "/api/v1/subtranslate/jobs/x/lines"},
		{http.MethodGet, "/api/v1/subtranslate/settings"},
		{http.MethodPatch, "/api/v1/subtranslate/settings"},
		{http.MethodGet, "/api/v1/subtranslate/info"},
		{http.MethodPost, "/api/v1/subtranslate/test"},
		{http.MethodGet, "/api/v1/subtranslate/glossary/1"},
		{http.MethodGet, "/api/v1/subtranslate/airing"},
	} {
		code, _ := env.call(r.method, r.path, "web-ana", "", map[string]any{})
		assert.Equal(t, http.StatusUnauthorized, code, r.method+" "+r.path)
	}

	code, _ := env.call(http.MethodGet, "/api/v1/subtranslate/settings", "web-ana", tok, nil)
	assert.Equal(t, http.StatusOK, code)
}

// subtranslateDeps on a bare core.App: every port that needs a missing part is left nil (that
// part of the translation is off), never a typed nil.
func TestSubtranslateDepsOnABareApp(t *testing.T) {
	d := subtranslateDeps(&core.App{}, nil)
	assert.Nil(t, d.Prefs)
	assert.Nil(t, d.Resume)
	assert.Nil(t, d.Finder)
	assert.Nil(t, d.TrackCache)
	assert.NotNil(t, d.Opening)
	assert.NotNil(t, d.ClientID)
	_, err := d.Provider()
	assert.ErrorIs(t, err, errNoDebridClient)
}

type fakePlayerPrefs struct {
	prefs *settings.PlayerPrefs
	err   error
	asked []int64
}

func (f *fakePlayerPrefs) PlayerPrefs(_ context.Context, pid int64) (*settings.PlayerPrefs, error) {
	f.asked = append(f.asked, pid)
	return f.prefs, f.err
}

func ptr[T any](v T) *T { return &v }

func TestSubtranslatePrefsReadTheProfilesTVPrefs(t *testing.T) {
	store := &fakePlayerPrefs{prefs: &settings.PlayerPrefs{TV: &settings.TVPlayerPrefs{
		AutoTranslateSubtitles: ptr(false), AutoSkipOpEd: ptr(true),
		IgnoredSubtitleLabels: ptr("signs"), PreferredSubtitleLanguages: ptr("spa,eng"),
	}}}
	v, err := subtranslatePrefs{store: store}.Prefs(context.Background(), 4)
	require.NoError(t, err)
	assert.Equal(t, []int64{4}, store.asked)
	assert.Equal(t, subtranslate.PrefsValues{AutoTranslate: ptr(false), IgnoredLabels: "signs", SubtitleLanguages: "spa,eng", AutoSkipOpening: ptr(true)}, v)

	v, err = subtranslatePrefs{store: &fakePlayerPrefs{prefs: &settings.PlayerPrefs{}}}.Prefs(context.Background(), 4)
	require.NoError(t, err)
	assert.Equal(t, subtranslate.PrefsValues{}, v, "nothing set: the server's defaults")

	_, err = subtranslatePrefs{store: &fakePlayerPrefs{err: errors.New("db")}}.Prefs(context.Background(), 4)
	assert.Error(t, err)
}

// The subtitle languages are shared by the TV and the web (#393): the shared value wins, and a
// profile that only set them on the web (before the shared section) gets them too.
func TestSubtranslatePrefsUseTheSharedSubtitleLanguages(t *testing.T) {
	store := &fakePlayerPrefs{prefs: &settings.PlayerPrefs{
		Shared: &settings.SharedPlayerPrefs{PreferredSubtitleLanguages: ptr("es-419")},
		TV:     &settings.TVPlayerPrefs{PreferredSubtitleLanguages: ptr("eng"), IgnoredSubtitleLabels: ptr("signs")},
	}}
	v, err := subtranslatePrefs{store: store}.Prefs(context.Background(), 4)
	require.NoError(t, err)
	assert.Equal(t, "es-419", v.SubtitleLanguages)
	assert.Equal(t, "signs", v.IgnoredLabels)
	assert.Equal(t, "eng", *store.prefs.TV.PreferredSubtitleLanguages, "the store's value is not changed")

	store = &fakePlayerPrefs{prefs: &settings.PlayerPrefs{Web: &settings.WebPlayerPrefs{
		VideoCore: []byte(`{"preferredSubtitleLanguage": "spa,es"}`),
	}}}
	v, err = subtranslatePrefs{store: store}.Prefs(context.Background(), 4)
	require.NoError(t, err)
	assert.Equal(t, subtranslate.PrefsValues{SubtitleLanguages: "spa,es"}, v)
}

// seriesPlatform answers one anime and its characters; any other method panics.
type seriesPlatform struct {
	platform.Platform
	detailsErr error
}

func (seriesPlatform) GetAnime(_ context.Context, id int) (*anilist.BaseAnime, error) {
	status := anilist.MediaStatusReleasing
	return &anilist.BaseAnime{ID: id, Status: &status, Episodes: ptr(12), Description: ptr("A show."),
		Title:             &anilist.BaseAnime_Title{English: ptr("Frieren"), Romaji: ptr("Sousou no Frieren"), UserPreferred: ptr("Sousou no Frieren")},
		Synonyms:          []*string{ptr("Frieren: Beyond Journey's End")},
		NextAiringEpisode: &anilist.BaseAnime_NextAiringEpisode{Episode: 6, AiringAt: 1_800_000_000}}, nil
}

func (p seriesPlatform) GetAnimeDetails(context.Context, int) (*anilist.AnimeDetailsById_Media, error) {
	if p.detailsErr != nil {
		return nil, p.detailsErr
	}
	return &anilist.AnimeDetailsById_Media{Characters: &anilist.AnimeDetailsById_Media_Characters{Edges: []*anilist.AnimeDetailsById_Media_Characters_Edges{
		{Node: &anilist.BaseCharacter{Name: &anilist.BaseCharacter_Name{Full: ptr("Frieren"), Native: ptr("フリーレン")}}},
		{Node: &anilist.BaseCharacter{Name: &anilist.BaseCharacter_Name{Full: ptr("Fern")}}},
		{Node: nil},
	}}}, nil
}

func TestSubtranslateCatalogReadsTheActivePlatform(t *testing.T) {
	c := subtranslateCatalog{platform: func() platform.Platform { return seriesPlatform{} }}
	info, err := c.Series(context.Background(), 52991)
	require.NoError(t, err)
	assert.Equal(t, []string{"Frieren", "Sousou no Frieren", "Frieren: Beyond Journey's End"}, info.Titles)
	assert.Equal(t, "A show.", info.Synopsis)
	assert.True(t, info.Releasing)
	assert.Equal(t, 6, info.NextEpisode)
	assert.Equal(t, time.Unix(1_800_000_000, 0), info.NextAiringAt)
	assert.Equal(t, 5, info.AiredEpisodes)
	assert.Equal(t, []string{"Frieren", "フリーレン", "Fern"}, info.CharacterNames)

	// The characters are only seeds: the series is answered without them.
	info, err = subtranslateCatalog{platform: func() platform.Platform { return seriesPlatform{detailsErr: errors.New("x")} }}.Series(context.Background(), 1)
	require.NoError(t, err)
	assert.Empty(t, info.CharacterNames)

	_, err = subtranslateCatalog{platform: func() platform.Platform { return nil }}.Series(context.Background(), 1)
	assert.ErrorIs(t, err, errNoPlatform)
}

type fakeEpisodeProgress struct {
	gotProfile int64
	byMedia    continuity.EpisodeProgressByMedia
}

func (f *fakeEpisodeProgress) GetEpisodeProgressCtx(ctx context.Context, _ []int) (continuity.EpisodeProgressByMedia, error) {
	f.gotProfile = profiles.IDFromContext(ctx)
	return f.byMedia, nil
}

func TestSubtranslateResumeReadsTheProfilesEpisodePosition(t *testing.T) {
	h := &fakeEpisodeProgress{byMedia: continuity.EpisodeProgressByMedia{7: {
		{EpisodeNumber: 2, PositionSec: 100, Completed: true},
		{EpisodeNumber: 3, PositionSec: 612.5},
	}}}
	r := subtranslateResume{history: h}
	assert.Equal(t, 612500*time.Millisecond, r.ResumePosition(context.Background(), 9, 7, 3))
	assert.Equal(t, int64(9), h.gotProfile)
	assert.Zero(t, r.ResumePosition(context.Background(), 9, 7, 2), "finished: from the start")
	assert.Zero(t, r.ResumePosition(context.Background(), 9, 7, 4), "never opened")
}

func TestChapterOpening(t *testing.T) {
	ch := func(title string, start, end time.Duration) subtranslate.Chapter {
		return subtranslate.Chapter{Title: title, Start: start, End: end}
	}
	o := chapterOpening{}
	assert.Equal(t, 110*time.Second, o.OpeningEnd(context.Background(), 1, 1, []subtranslate.Chapter{
		ch("Prologue", 0, 20*time.Second), ch("Opening", 20*time.Second, 110*time.Second), ch("Part A", 110*time.Second, 600*time.Second),
	}))
	assert.Equal(t, 90*time.Second, o.OpeningEnd(context.Background(), 1, 1, []subtranslate.Chapter{ch("OP", 0, 90*time.Second)}))
	assert.Equal(t, 90*time.Second, o.OpeningEnd(context.Background(), 1, 1, []subtranslate.Chapter{ch("op 2", 0, 90*time.Second)}))
	assert.Zero(t, o.OpeningEnd(context.Background(), 1, 1, []subtranslate.Chapter{ch("Chapter 1", 0, 90*time.Second), ch("Operation", 90*time.Second, 200*time.Second)}))
	assert.Zero(t, o.OpeningEnd(context.Background(), 1, 1, nil))
}

type recordedSend struct {
	client, event string
	noLog         []bool
}

type fakeSender struct{ sent []recordedSend }

func (f *fakeSender) SendEventTo(clientID string, t string, _ interface{}, noLog ...bool) {
	f.sent = append(f.sent, recordedSend{clientID, t, noLog})
}

func TestSubtranslateEventsGoOnlyToTheDevice(t *testing.T) {
	ws := &fakeSender{}
	e := subtranslateEvents{ws: ws}
	e.SendTo("tv-a", "subtitle-translation", map[string]any{"state": "ready"})
	e.SendTo("", "subtitle-translation", nil)
	assert.Equal(t, []recordedSend{{"tv-a", "subtitle-translation", []bool{true}}}, ws.sent, "unlogged, never broadcast")
}
