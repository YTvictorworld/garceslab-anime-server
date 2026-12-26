package host

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/episodetags"
	"seanime/internal/shared/eventbus"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

type probeEvent struct{ N int }

var probeTopic = eventbus.NewTopic[probeEvent]("host-test.probe")

// fakeModule records what host does with it in a shared journal.
type fakeModule struct {
	name     string
	journal  *[]string
	startErr error
	stopErr  error
	bus      *eventbus.Bus
}

func (m *fakeModule) Name() string { return m.name }

func (m *fakeModule) Routes(v1 *echo.Group) {
	*m.journal = append(*m.journal, "routes "+m.name)
	v1.GET("/"+m.name, func(c echo.Context) error { return c.String(http.StatusOK, m.name) })
}

func (m *fakeModule) Start(context.Context) error {
	*m.journal = append(*m.journal, "start "+m.name)
	return m.startErr
}

func (m *fakeModule) Stop(ctx context.Context) error {
	// The bus closes after the modules: it must still accept subscriptions here.
	if m.bus != nil {
		if _, err := eventbus.Subscribe(m.bus, probeTopic, eventbus.Options{Name: m.name}); err != nil {
			*m.journal = append(*m.journal, "stop "+m.name+" (bus already closed)")
			return err
		}
	}
	if _, ok := ctx.Deadline(); !ok {
		*m.journal = append(*m.journal, "stop "+m.name+" (no deadline)")
	}
	*m.journal = append(*m.journal, "stop "+m.name)
	return m.stopErr
}

func newTestSet(t *testing.T, mods ...*fakeModule) (*moduleSet, *eventbus.Bus, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	logger := zerolog.New(&logs)
	bus := eventbus.New(logger)
	list := make([]Module, len(mods))
	for i, m := range mods {
		m.bus = bus
		list[i] = m
	}
	set, err := buildModuleSet(logger, bus, list)
	if err != nil {
		t.Fatalf("buildModuleSet: %v", err)
	}
	return set, bus, &logs
}

// noPlatform stands for the active AniList platform: these tests never ask it anything.
func noPlatform() platform.Platform { return nil }

func journalOf(j []string) string { return strings.Join(j, ", ") }

func TestModulesStartInOrderAndStopInReverseBeforeTheBusCloses(t *testing.T) {
	var j []string
	set, bus, logs := newTestSet(t, &fakeModule{name: "a", journal: &j}, &fakeModule{name: "b", journal: &j})

	e := echo.New()
	set.routes(e.Group("/api").Group("/v1"))
	if err := set.start(context.Background()); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := set.stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}

	want := "routes a, routes b, start a, start b, stop b, stop a"
	if got := journalOf(j); got != want {
		t.Fatalf("journal = %q, want %q", got, want)
	}
	if _, err := eventbus.Subscribe(bus, probeTopic, eventbus.Options{}); !errors.Is(err, eventbus.ErrClosed) {
		t.Fatalf("bus still open after stop: %v", err)
	}
	if !strings.Contains(logs.String(), `"module":"a"`) || !strings.Contains(logs.String(), "host: Module started") {
		t.Fatalf("module start not logged: %s", logs.String())
	}

	// The routes answer under /api/v1.
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/b", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "b" {
		t.Fatalf("GET /api/v1/b = %d %q", rec.Code, rec.Body.String())
	}
}

func TestAFailedStartStopsTheModulesAlreadyStarted(t *testing.T) {
	var j []string
	boom := errors.New("boom")
	set, _, _ := newTestSet(t,
		&fakeModule{name: "a", journal: &j},
		&fakeModule{name: "b", journal: &j, startErr: boom},
		&fakeModule{name: "c", journal: &j})

	err := set.start(context.Background())
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "module b: start") {
		t.Fatalf("start error = %v, want boom from module b", err)
	}
	// b never started, so only a stops; c never starts.
	if got, want := journalOf(j), "start a, start b, stop a"; got != want {
		t.Fatalf("journal = %q, want %q", got, want)
	}
}

func TestEveryModuleStopsEvenIfOneFails(t *testing.T) {
	var j []string
	bad := errors.New("stuck")
	set, _, logs := newTestSet(t,
		&fakeModule{name: "a", journal: &j},
		&fakeModule{name: "b", journal: &j, stopErr: bad},
		&fakeModule{name: "c", journal: &j})
	if err := set.start(context.Background()); err != nil {
		t.Fatal(err)
	}
	err := set.stop()
	if !errors.Is(err, bad) || !strings.Contains(err.Error(), "module b: stop") {
		t.Fatalf("stop error = %v, want stuck from module b", err)
	}
	if got, want := journalOf(j), "start a, start b, start c, stop c, stop b, stop a"; got != want {
		t.Fatalf("journal = %q, want %q", got, want)
	}
	if !strings.Contains(logs.String(), "host: Module did not stop cleanly") {
		t.Fatalf("stop failure not logged: %s", logs.String())
	}
	// A second stop (nothing started any more) is harmless.
	if err := set.stop(); err != nil {
		t.Fatalf("second stop: %v", err)
	}
}

func TestInvalidModuleLists(t *testing.T) {
	var j []string
	logger := zerolog.Nop()
	bus := eventbus.New(logger)
	defer bus.Close()
	cases := map[string][]Module{
		"duplicate": {&fakeModule{name: "a", journal: &j}, &fakeModule{name: "a", journal: &j}},
		"no name":   {&fakeModule{name: "", journal: &j}},
		"nil":       {nil},
	}
	for name, list := range cases {
		if _, err := buildModuleSet(logger, bus, list); err == nil {
			t.Errorf("%s: buildModuleSet accepted the list", name)
		}
	}
}

// The parked features' skeletons (S-16a) build, start and stop next to the real modules, with
// names no real module uses.
func TestParkedModulesStartAndStop(t *testing.T) {
	var names []string
	for _, m := range parkedModules() {
		names = append(names, m.Name())
	}
	if strings.Join(names, ",") != "discord,report,libraryexplorer,extensionplayground,offline,onlinestream,manga,torrentclients,autodownloader,mediaplayers,scanner,mpvcore,nakama" {
		t.Fatalf("parked modules = %v, want [discord report libraryexplorer extensionplayground offline onlinestream manga torrentclients autodownloader mediaplayers scanner mpvcore nakama]", names)
	}
	mods := append(activeModules(Deps{Logger: zerolog.Nop(), DataDir: t.TempDir(), IsOffline: func() bool { return false },
		ActivePlatform: noPlatform}), parkedModules()...)
	set, err := buildModuleSet(zerolog.Nop(), eventbus.New(zerolog.Nop()), mods)
	if err != nil {
		t.Fatal(err)
	}
	if err := set.start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := set.stop(); err != nil {
		t.Fatal(err)
	}
}

// A parked feature's skeleton is logged as "Module parked", a real module as "Module started".
func TestParkedModulesAreLoggedAsParked(t *testing.T) {
	var logs bytes.Buffer
	logger := zerolog.New(&logs)
	mods := append(activeModules(Deps{Logger: zerolog.Nop(), DataDir: t.TempDir(), IsOffline: func() bool { return false },
		ActivePlatform: noPlatform}), parkedModules()...)
	set, err := buildModuleSet(logger, eventbus.New(zerolog.Nop()), mods)
	if err != nil {
		t.Fatal(err)
	}
	if err := set.start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = set.stop() })
	for _, m := range parkedModules() {
		want := fmt.Sprintf(`"module":"%s","message":"host: Module parked"`, m.Name())
		if !strings.Contains(logs.String(), want) {
			t.Errorf("no %s in the log:\n%s", want, logs.String())
		}
	}
	if !strings.Contains(logs.String(), `"module":"episodetags","message":"host: Module started"`) {
		t.Errorf("episodetags not logged as started:\n%s", logs.String())
	}
	if !strings.Contains(logs.String(), `"module":"catalog","message":"host: Module started"`) {
		t.Errorf("catalog not logged as started:\n%s", logs.String())
	}
	if strings.Contains(logs.String(), `"message":"host: Module started"`) && strings.Count(logs.String(), "host: Module started") != 6 {
		t.Errorf("a parked module was logged as started:\n%s", logs.String())
	}
}

// The real module list (episodetags since S-08, catalog first since S-17b, titleindex and
// tvupdates since S-09, library's list routes since S-12, the subtitle translation; profiles only
// when core.NewApp built it,
// see profiles_test.go) builds, starts and stops; an empty list too.
func TestActiveModulesStartAndStop(t *testing.T) {
	mods := activeModules(Deps{Logger: zerolog.Nop(), DataDir: t.TempDir(), IsOffline: func() bool { return false },
		ActivePlatform: noPlatform})
	var names []string
	for _, m := range mods {
		names = append(names, m.Name())
	}
	if strings.Join(names, ",") != "catalog,episodetags,titleindex,tvupdates,library,subtranslate" {
		t.Fatalf("active modules = %v, want [catalog episodetags titleindex tvupdates library subtranslate]", names)
	}
	for _, list := range [][]Module{mods, nil} {
		set, err := buildModuleSet(zerolog.Nop(), eventbus.New(zerolog.Nop()), list)
		if err != nil {
			t.Fatal(err)
		}
		if err := set.start(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := set.stop(); err != nil {
			t.Fatal(err)
		}
	}
}

// askedPlatform records the anime the catalog asks for; any other method panics.
type askedPlatform struct {
	platform.Platform
	asked []int
}

func (p *askedPlatform) GetAnime(_ context.Context, mediaID int) (*anilist.BaseAnime, error) {
	p.asked = append(p.asked, mediaID)
	return &anilist.BaseAnime{}, nil // no MyAnimeList id: the tags answer "unavailable"
}

// The episode tags get their Catalog from the catalog module (S-17b, replacing host's
// legacyCatalog), and it asks the platform that is active at the time of each request.
func TestEpisodeTagsAskTheCatalogModuleAndTheActivePlatform(t *testing.T) {
	t.Setenv(episodetags.DisableEnvVar, "")
	first, second := &askedPlatform{}, &askedPlatform{}
	active := platform.Platform(first)
	mods := activeModules(Deps{Logger: zerolog.Nop(), DataDir: t.TempDir(), IsOffline: func() bool { return true },
		ActivePlatform: func() platform.Platform { return active }})
	set, err := buildModuleSet(zerolog.Nop(), eventbus.New(zerolog.Nop()), mods)
	if err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	set.routes(e.Group("/api").Group("/v1"))
	if err := set.start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = set.stop() })

	get := func(path string) {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "unavailable") {
			t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
		}
	}
	get("/api/v1/anime/episode-tags/21")
	active = second
	get("/api/v1/anime/episode-tags/22")
	if fmt.Sprint(first.asked) != "[21]" || fmt.Sprint(second.asked) != "[22]" {
		t.Fatalf("platforms asked %v and %v, want [21] and [22]", first.asked, second.asked)
	}
}
