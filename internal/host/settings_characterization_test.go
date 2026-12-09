//go:build !windows

package host

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Characterization tests of startup and of the app settings (refactor step S-07, PLAN §8.6:
// internal/core has no tests). They lock what the server does today, right or wrong, so that
// replacing the settings global keeps it. Both run the real startup in a child process, like the
// smoke test, so the globals of one run never leak into another.

// settingsProbeChildEnv makes the test binary run runSettingsProbe instead of the tests.
const settingsProbeChildEnv = "GARCESLAB_HOST_SETTINGS_PROBE_CHILD"

const settingsProbePrefix = "SETTINGS_PROBE "

// settingsProbeFacts is what the probe reports about the settings and the modules that depend on
// them, at one point of startup or after a save.
type settingsProbeFacts struct {
	Phase string `json:"phase"`
	// CachedIsAppSettings: the settings cache (what Database.GetSettings answers) and
	// core.App.Settings are the same value.
	CachedIsAppSettings bool `json:"cachedIsAppSettings"`
	// CachedIsSaved / AppSettingsIsSaved: they are the value just passed to UpsertSettings.
	CachedIsSaved      bool   `json:"cachedIsSaved"`
	AppSettingsIsSaved bool   `json:"appSettingsIsSaved"`
	ID                 uint   `json:"id"`
	LibraryNil         bool   `json:"libraryNil"`
	LibraryDir         string `json:"libraryDir"`
	AutoPlayNext       bool   `json:"autoPlayNext"`
	// The modules InitOrRefreshModules builds again (replaced) or keeps.
	HasMediaPlayerRepository        bool `json:"hasMediaPlayerRepository"`
	MediaPlayerRepositoryReplaced   bool `json:"mediaPlayerRepositoryReplaced"`
	HasTorrentClientRepository      bool `json:"hasTorrentClientRepository"`
	TorrentClientRepositoryReplaced bool `json:"torrentClientRepositoryReplaced"`
	PlaybackManagerReplaced         bool `json:"playbackManagerReplaced"`
	AutoScannerReplaced             bool `json:"autoScannerReplaced"`
}

// cachedAppSettings is the value the app's settings cache holds now. The legacy bridge
// db.CurrSettings must read the same store: the probe stops if it doesn't.
func cachedAppSettings(app *core.App) *models.Settings {
	cached := app.Database.SettingsStore().Get()
	if bridge := db.CurrSettings(); bridge != cached {
		fmt.Printf("db.CurrSettings() = %p, the app database's store holds %p\n", bridge, cached)
		os.Exit(5)
	}
	return cached
}

// probeSettings is the value the probe saves; libraryDir is a real folder.
func probeSettings(libraryDir string, autoPlayNext bool) *models.Settings {
	return &models.Settings{
		BaseModel: models.BaseModel{ID: 1, UpdatedAt: time.Now()},
		Library: &models.LibrarySettings{
			LibraryPath:         libraryDir,
			LibraryPaths:        []string{},
			AutoPlayNextEpisode: autoPlayNext,
			TorrentProvider:     "none",
		},
		MediaPlayer: &models.MediaPlayerSettings{Default: "mpv", Host: "127.0.0.1"},
		Torrent:     &models.TorrentSettings{Default: "qbittorrent", QBittorrentHost: "127.0.0.1", QBittorrentPort: 1},
	}
}

// runSettingsProbe starts the app as host.Run does (startApp: flags, core.NewApp, which calls
// InitOrRefreshModules), then saves the settings twice as the settings handlers do
// (UpsertSettings, then InitOrRefreshModules), and prints what it sees after each step.
func runSettingsProbe() {
	app, flags, _ := startApp(nil)

	var saved *models.Settings
	prevMediaPlayer, prevTorrentClient := app.MediaPlayerRepository, app.TorrentClientRepository
	prevPlayback, prevAutoScanner := app.PlaybackManager, app.AutoScanner
	report := func(phase string) {
		cached := cachedAppSettings(app)
		f := settingsProbeFacts{
			Phase:                           phase,
			CachedIsAppSettings:             cached != nil && cached == app.Settings,
			CachedIsSaved:                   saved != nil && cached == saved,
			AppSettingsIsSaved:              saved != nil && app.Settings == saved,
			HasMediaPlayerRepository:        app.MediaPlayerRepository != nil,
			MediaPlayerRepositoryReplaced:   app.MediaPlayerRepository != prevMediaPlayer,
			HasTorrentClientRepository:      app.TorrentClientRepository != nil,
			TorrentClientRepositoryReplaced: app.TorrentClientRepository != prevTorrentClient,
			PlaybackManagerReplaced:         app.PlaybackManager != prevPlayback,
			AutoScannerReplaced:             app.AutoScanner != prevAutoScanner,
			LibraryDir:                      app.LibraryDir,
		}
		if cached != nil {
			f.ID = cached.ID
			f.LibraryNil = cached.Library == nil
			if cached.Library != nil {
				f.AutoPlayNext = cached.Library.AutoPlayNextEpisode
			}
		}
		line, _ := json.Marshal(f)
		fmt.Println(settingsProbePrefix + string(line))
		prevMediaPlayer, prevTorrentClient = app.MediaPlayerRepository, app.TorrentClientRepository
		prevPlayback, prevAutoScanner = app.PlaybackManager, app.AutoScanner
	}

	report("startup")
	if os.Getenv("SETTINGS_PROBE_SAVE") != "1" {
		os.Exit(0)
	}

	libraryDir := filepath.Join(flags.DataDir, "library")
	_ = os.MkdirAll(libraryDir, 0o755)
	for i, phase := range []string{"refreshed", "refreshed-again"} {
		saved = probeSettings(libraryDir, i == 0)
		if _, err := app.Database.UpsertSettings(saved); err != nil {
			fmt.Println("save failed:", err)
			os.Exit(4)
		}
		report("saved")
		app.InitOrRefreshModules()
		report(phase)
	}
	os.Exit(0)
}

// runProbe runs the probe on dataDir and returns its reports in order.
func runProbe(t *testing.T, dir, dataDir string, save bool) []settingsProbeFacts {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-datadir", dataDir, "-host", "127.0.0.1", "-port", strconv.Itoa(freePort(t)))
	cmd.Env = append(childEnv(dir), settingsProbeChildEnv+"=1", raceLogEnv(t, dir))
	if save {
		cmd.Env = append(cmd.Env, "SETTINGS_PROBE_SAVE=1")
	}
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start the probe: %v", err)
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("probe exited with %v:\n%s", err, out.String())
		}
	case <-time.After(3 * time.Minute):
		_ = cmd.Process.Kill()
		<-done
		t.Fatalf("probe still running after 3 minutes:\n%s", out.String())
	}
	if strings.Contains(out.String(), "panic:") {
		t.Fatalf("the probe panicked:\n%s", out.String())
	}
	checkRaces(t, dir)
	var facts []settingsProbeFacts
	sc := bufio.NewScanner(bytes.NewReader(out.Bytes()))
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		i := strings.Index(line, settingsProbePrefix)
		if i < 0 {
			continue
		}
		var f settingsProbeFacts
		if err := json.Unmarshal([]byte(line[i+len(settingsProbePrefix):]), &f); err != nil {
			t.Fatalf("bad probe line %q: %v", line, err)
		}
		facts = append(facts, f)
	}
	return facts
}

func checkProbe(t *testing.T, got, want settingsProbeFacts) {
	t.Helper()
	if got != want {
		t.Errorf("phase %q:\n got  %+v\n want %+v", want.Phase, got, want)
	}
}

// TestSettingsAfterStartupAndSave locks, on an empty data folder and then on the same folder with
// saved settings, what core.NewApp leaves in the settings cache and in core.App, and what a save
// followed by InitOrRefreshModules changes.
func TestSettingsAfterStartupAndSave(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	libraryDir := filepath.Join(dataDir, "library")

	facts := runProbe(t, dir, dataDir, true)
	if len(facts) != 5 {
		t.Fatalf("got %d probe reports, want 5: %+v", len(facts), facts)
	}
	// Empty database: the cache holds the empty settings GetSettings returned (ID 0, no
	// sections), and core.App.Settings is that same value. Without a MediaPlayer or Torrent
	// section, InitOrRefreshModules doesn't build the media player or torrent client modules.
	checkProbe(t, facts[0], settingsProbeFacts{
		Phase: "startup", CachedIsAppSettings: true, ID: 0, LibraryNil: true,
	})
	// UpsertSettings alone: the cache holds the saved value at once; core.App.Settings and the
	// modules still have the old one until InitOrRefreshModules runs.
	checkProbe(t, facts[1], settingsProbeFacts{
		Phase: "saved", CachedIsSaved: true, ID: 1, AutoPlayNext: true,
	})
	// InitOrRefreshModules: core.App.Settings is the saved value (the same pointer as the cache),
	// the library folder is set, and the media player and torrent client modules are built.
	// The playback manager and the auto scanner are kept (they get the new settings).
	checkProbe(t, facts[2], settingsProbeFacts{
		Phase: "refreshed", CachedIsAppSettings: true, CachedIsSaved: true, AppSettingsIsSaved: true,
		ID: 1, LibraryDir: libraryDir, AutoPlayNext: true,
		HasMediaPlayerRepository: true, MediaPlayerRepositoryReplaced: true,
		HasTorrentClientRepository: true, TorrentClientRepositoryReplaced: true,
	})
	checkProbe(t, facts[3], settingsProbeFacts{
		Phase: "saved", CachedIsSaved: true, ID: 1, LibraryDir: libraryDir, AutoPlayNext: false,
		HasMediaPlayerRepository: true, HasTorrentClientRepository: true,
	})
	// Every refresh builds the media player and torrent client modules again.
	checkProbe(t, facts[4], settingsProbeFacts{
		Phase: "refreshed-again", CachedIsAppSettings: true, CachedIsSaved: true, AppSettingsIsSaved: true,
		ID: 1, LibraryDir: libraryDir, AutoPlayNext: false,
		HasMediaPlayerRepository: true, MediaPlayerRepositoryReplaced: true,
		HasTorrentClientRepository: true, TorrentClientRepositoryReplaced: true,
	})

	// Restart on the same folder: the saved settings are read once at startup, cached and
	// shared with core.App, and the modules are built from them (the "replaced" facts compare
	// with the end of startup, so they are false here).
	facts = runProbe(t, dir, dataDir, false)
	if len(facts) != 1 {
		t.Fatalf("got %d probe reports, want 1: %+v", len(facts), facts)
	}
	checkProbe(t, facts[0], settingsProbeFacts{
		Phase: "startup", CachedIsAppSettings: true, ID: 1, LibraryDir: libraryDir, AutoPlayNext: false,
		HasMediaPlayerRepository: true, HasTorrentClientRepository: true,
	})
}

// knownRaces are data races that already happen on main when the settings are saved, in legacy
// code that doesn't use the settings cache (issue #109, with how to reproduce them). These
// tests tolerate them, matched by the functions at the top of both accesses, so that any other
// race still fails the test. Fixing one of them deletes its entry.
var knownRaces = [][]string{
	{"autoscanner.(*AutoScanner).SetSettings(", "autoscanner.(*AutoScanner).Start.func1("},
	{"autodownloader.(*AutoDownloader).SetSettings.func2(", "autodownloader.(*AutoDownloader).start("},
	{"presence.(*Presence).SetSettings("},
	{"torrentstream.(*Repository).listenToMediaPlayerEvents("},
}

// raceLogEnv makes a child built with -race write its race reports to files in dir (race.<pid>)
// instead of its output, and exit normally, so that checkRaces can tell known races from new
// ones. Without -race it changes nothing.
func raceLogEnv(t *testing.T, dir string) string {
	t.Helper()
	return "GORACE=exitcode=0 log_path=" + filepath.Join(dir, "race")
}

// checkRaces fails the test for every race report in dir that isn't in knownRaces.
func checkRaces(t *testing.T, dir string) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dir, "race.*"))
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, report := range strings.Split(string(content), "WARNING: DATA RACE")[1:] {
			if !isKnownRace(report) {
				t.Errorf("new data race:\n%s", report)
			}
		}
		_ = os.Remove(file) // reported once, even if the server starts again in the same dir
	}
}

// isKnownRace reports whether the top frames of the two accesses of a race report match an entry
// of knownRaces.
func isKnownRace(report string) bool {
	lines := strings.Split(report, "\n")
	var top []string
	for i, line := range lines {
		l := strings.TrimSpace(line)
		if i+1 < len(lines) && (strings.HasPrefix(l, "Write at") || strings.HasPrefix(l, "Read at") ||
			strings.HasPrefix(l, "Previous write at") || strings.HasPrefix(l, "Previous read at")) {
			top = append(top, strings.TrimSpace(lines[i+1]))
		}
	}
	frames := strings.Join(top, "\n")
	for _, known := range knownRaces {
		all := len(top) == 2
		for _, fn := range known {
			all = all && strings.Contains(frames, fn)
		}
		if all {
			return true
		}
	}
	return false
}

// serverProcess is the real server (host.Run) running in a child process.
type serverProcess struct {
	t      *testing.T
	cmd    *exec.Cmd
	out    *lockedBuffer
	exited chan error
	port   int
	done   bool
}

func startServerProcess(t *testing.T, dir, dataDir string) *serverProcess {
	t.Helper()
	port := freePort(t)
	cmd := exec.Command(os.Args[0], "-datadir", dataDir, "-host", "127.0.0.1", "-port", strconv.Itoa(port))
	cmd.Env = append(childEnv(dir), raceLogEnv(t, dir))
	cmd.Dir = dir
	s := &serverProcess{t: t, cmd: cmd, out: &lockedBuffer{}, exited: make(chan error, 1), port: port}
	cmd.Stdout = s.out
	cmd.Stderr = s.out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start the server: %v", err)
	}
	go func() { s.exited <- cmd.Wait() }()
	t.Cleanup(func() {
		if !s.done {
			_ = cmd.Process.Kill()
			<-s.exited
		}
		if t.Failed() {
			t.Logf("server output:\n%s", s.out.String())
		}
	})
	waitForStatus(t, port, s.exited)
	s.waitForLog(fmt.Sprintf("Seanime started at http://127.0.0.1:%d", port), 1)
	return s
}

// stop sends SIGTERM and waits for exit code 0.
func (s *serverProcess) stop() {
	s.t.Helper()
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		s.t.Fatalf("SIGTERM: %v", err)
	}
	select {
	case err := <-s.exited:
		s.done = true
		if err != nil {
			s.t.Fatalf("server exited with %v after SIGTERM", err)
		}
	case <-time.After(30 * time.Second):
		s.t.Fatal("server still running 30 s after SIGTERM")
	}
	if strings.Contains(s.out.String(), "panic:") {
		s.t.Fatalf("the server panicked")
	}
	checkRaces(s.t, s.cmd.Dir)
}

// waitForLog waits until line appears at least n times in the output.
func (s *serverProcess) waitForLog(line string, n int) {
	s.t.Helper()
	for deadline := time.Now().Add(30 * time.Second); strings.Count(s.out.String(), line) < n; {
		if time.Now().After(deadline) {
			s.t.Fatalf("%q appears %d times in the output, want %d", line, strings.Count(s.out.String(), line), n)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (s *serverProcess) call(method, path, body string) (int, map[string]any) {
	s.t.Helper()
	req, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", s.port, path), strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var answer map[string]any
	if err := json.Unmarshal(raw, &answer); err != nil {
		s.t.Fatalf("%s %s: not JSON: %s", method, path, raw)
	}
	return res.StatusCode, answer
}

// libraryField reads data[.settings].library.<field> from an answer.
func libraryField(t *testing.T, answer map[string]any, inStatus bool, field string) any {
	t.Helper()
	data, _ := answer["data"].(map[string]any)
	if inStatus {
		data, _ = data["settings"].(map[string]any)
	}
	library, _ := data["library"].(map[string]any)
	if library == nil {
		t.Fatalf("no library settings in %v", answer)
	}
	return library[field]
}

// eventsClient is a websocket client of /events, as the web and the TV app use.
type eventsClient struct {
	mu       sync.Mutex
	settings []map[string]any // payloads of the "settings" events, in order
	conn     *websocket.Conn
}

func connectEvents(t *testing.T, port int) *eventsClient {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(fmt.Sprintf("ws://127.0.0.1:%d/events?id=s07-probe&platform=web", port), nil)
	if err != nil {
		t.Fatalf("connect to /events: %v", err)
	}
	c := &eventsClient{conn: conn}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var ev struct {
				Type    string         `json:"type"`
				Payload map[string]any `json:"payload"`
			}
			if json.Unmarshal(msg, &ev) == nil && ev.Type == "settings" {
				c.mu.Lock()
				c.settings = append(c.settings, ev.Payload)
				c.mu.Unlock()
			}
		}
	}()
	return c
}

// waitForSettingsEvent waits for the n-th "settings" event and returns its payload.
func (c *eventsClient) waitForSettingsEvent(t *testing.T, n int) map[string]any {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; {
		c.mu.Lock()
		if len(c.settings) >= n {
			ev := c.settings[n-1]
			c.mu.Unlock()
			return ev
		}
		c.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatalf("no settings event number %d over the websocket", n)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestSettingsSavedThroughTheAPI locks what saving the settings through the API does, as the web
// does it (first-run screen, the settings page, one setting), and what a restart reads back.
func TestSettingsSavedThroughTheAPI(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	const refreshed = "Refreshed modules" // "app: Refreshed modules", in colour on the console
	const noMediaPlayer = "Did not initialize media player module, no settings found"

	s := startServerProcess(t, dir, dataDir)
	// Startup refreshes the modules once; with no saved settings there is no media player.
	s.waitForLog(refreshed, 1)
	if n := strings.Count(s.out.String(), noMediaPlayer); n != 1 {
		t.Fatalf("%q appears %d times at startup, want 1", noMediaPlayer, n)
	}

	// 1. Empty database: GET /settings answers an error whose text is the OS, and the status
	// has no settings (the web shows the first-run screen).
	code, answer := s.call(http.MethodGet, "/api/v1/settings", "")
	if code != http.StatusInternalServerError || answer["error"] != runtime.GOOS {
		t.Fatalf("GET /settings on an empty database = %d %v, want 500 {error: %q}", code, answer, runtime.GOOS)
	}
	_, answer = s.call(http.MethodGet, "/api/v1/status", "")
	if data, _ := answer["data"].(map[string]any); data == nil || data["settings"] != nil {
		t.Fatalf("status settings on an empty database = %v, want null", answer)
	}

	events := connectEvents(t, s.port)

	// 2. The first-run screen (POST /start). The answer is the status, with the new settings;
	// the websocket clients get a "settings" event with them; modules are refreshed once more.
	code, answer = s.call(http.MethodPost, "/api/v1/start", `{"library":{"torrentProvider":"none","autoPlayNextEpisode":true},`+
		`"mediaPlayer":{"default":"mpv","host":"127.0.0.1"},"torrent":{"default":"qbittorrent"},`+
		`"anilist":{},"discord":{},"manga":{},"notifications":{},"nakama":{}}`)
	if code != http.StatusOK || libraryField(t, answer, true, "autoPlayNextEpisode") != true {
		t.Fatalf("POST /start = %d %v", code, answer)
	}
	if ev := events.waitForSettingsEvent(t, 1); ev["id"] != float64(1) || ev["library"].(map[string]any)["autoPlayNextEpisode"] != true {
		t.Fatalf("settings event after /start = %v", ev)
	}
	s.waitForLog(refreshed, 2)
	_, answer = s.call(http.MethodGet, "/api/v1/settings", "")
	if answer["data"].(map[string]any)["id"] != float64(1) || libraryField(t, answer, false, "autoPlayNextEpisode") != true {
		t.Fatalf("GET /settings after /start = %v", answer)
	}

	// 3. The settings page (PATCH /settings, the whole form): the next GET sees the new value.
	code, answer = s.call(http.MethodPatch, "/api/v1/settings", `{"library":{"torrentProvider":"none","autoPlayNextEpisode":false},`+
		`"mediaPlayer":{"default":"mpv","host":"127.0.0.1"},"torrent":{"default":"qbittorrent"},`+
		`"anilist":{},"discord":{},"manga":{},"notifications":{},"nakama":{}}`)
	if code != http.StatusOK || libraryField(t, answer, true, "autoPlayNextEpisode") != false {
		t.Fatalf("PATCH /settings = %d %v", code, answer)
	}
	if ev := events.waitForSettingsEvent(t, 2); ev["library"].(map[string]any)["autoPlayNextEpisode"] != false {
		t.Fatalf("settings event after PATCH /settings = %v", ev)
	}
	s.waitForLog(refreshed, 3)
	_, answer = s.call(http.MethodGet, "/api/v1/settings", "")
	if libraryField(t, answer, false, "autoPlayNextEpisode") != false {
		t.Fatalf("GET /settings after PATCH /settings = %v", answer)
	}

	// 4. One setting (PATCH /settings/path).
	code, answer = s.call(http.MethodPatch, "/api/v1/settings/path", `{"path":"library.autoPlayNextEpisode","value":true}`)
	if code != http.StatusOK || libraryField(t, answer, true, "autoPlayNextEpisode") != true {
		t.Fatalf("PATCH /settings/path = %d %v", code, answer)
	}
	if ev := events.waitForSettingsEvent(t, 3); ev["library"].(map[string]any)["autoPlayNextEpisode"] != true {
		t.Fatalf("settings event after PATCH /settings/path = %v", ev)
	}
	s.waitForLog(refreshed, 4)
	_, answer = s.call(http.MethodGet, "/api/v1/settings", "")
	if libraryField(t, answer, false, "autoPlayNextEpisode") != true {
		t.Fatalf("GET /settings after PATCH /settings/path = %v", answer)
	}
	if n := strings.Count(s.out.String(), noMediaPlayer); n != 1 {
		t.Fatalf("%q appears %d times after the saves, want only the one at startup", noMediaPlayer, n)
	}
	s.stop()

	// 5. Restart on the same folder: the saved settings are back, and the modules that need them
	// are built at startup.
	s = startServerProcess(t, dir, dataDir)
	s.waitForLog(refreshed, 1)
	_, answer = s.call(http.MethodGet, "/api/v1/settings", "")
	if answer["data"].(map[string]any)["id"] != float64(1) || libraryField(t, answer, false, "autoPlayNextEpisode") != true {
		t.Fatalf("GET /settings after a restart = %v", answer)
	}
	_, answer = s.call(http.MethodGet, "/api/v1/status", "")
	if libraryField(t, answer, true, "autoPlayNextEpisode") != true {
		t.Fatalf("status after a restart = %v", answer)
	}
	if strings.Contains(s.out.String(), noMediaPlayer) {
		t.Fatalf("%q after a restart with saved settings", noMediaPlayer)
	}
	s.stop()
}

// TestIsKnownRace checks the race filter itself: a known pair is tolerated, anything else isn't.
func TestIsKnownRace(t *testing.T) {
	known := `
Write at 0x00c00017ac28 by goroutine 109:
  seanime/internal/library/autoscanner.(*AutoScanner).SetSettings()
      /src/internal/library/autoscanner/autoscanner.go:132 +0xa4

Previous read at 0x00c00017ac28 by goroutine 75:
  seanime/internal/library/autoscanner.(*AutoScanner).Start.func1()
      /src/internal/library/autoscanner/autoscanner.go:119 +0x34
`
	if !isKnownRace(known) {
		t.Error("a known race was not recognised")
	}
	other := strings.ReplaceAll(known, "autoscanner.(*AutoScanner).Start.func1()", "db.(*Database).GetSettings()")
	if isKnownRace(other) {
		t.Error("a race with only one known side was tolerated")
	}
	if isKnownRace("Write at 0x0 by goroutine 1:\n  seanime/internal/database/db.(*Database).UpsertSettings()\n") {
		t.Error("an unknown race was tolerated")
	}
}
