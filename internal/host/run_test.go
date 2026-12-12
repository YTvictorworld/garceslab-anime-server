//go:build !windows

package host

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The startup smoke test runs the real server: this test binary starts itself again with
// smokeChildEnv set, and TestMain then calls Run instead of the tests, exactly as main.go does
// (with an empty web folder: API only).
const smokeChildEnv = "GARCESLAB_HOST_SMOKE_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(settingsProbeChildEnv) == "1" {
		runSettingsProbe() // exits
	}
	if os.Getenv(smokeChildEnv) == "1" {
		Run(embed.FS{}, nil) // returns only in update mode, which the test doesn't use
		os.Exit(3)
	}
	os.Exit(m.Run())
}

// lockedBuffer collects the server's output while it runs.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// childEnv is the test's environment without any SEANIME_* setting, with HOME and the XDG
// folders in dir, so the server can't see or touch a real installation.
func childEnv(dir string) []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "SEANIME_") || name == "HOME" || strings.HasPrefix(name, "XDG_") || name == "TEST_ENV" {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		smokeChildEnv+"=1",
		"HOME="+filepath.Join(dir, "home"),
		"XDG_CONFIG_HOME="+filepath.Join(dir, "home", ".config"),
		"XDG_CACHE_HOME="+filepath.Join(dir, "home", ".cache"),
	)
}

// TestServerStartsAnswersAndStopsCleanly starts the server on an empty data folder, checks that
// /api/v1/status answers, sends SIGTERM (what "docker stop" sends) and checks that it exits with
// code 0 after writing its log file, as before internal/host existed.
func TestServerStartsAnswersAndStopsCleanly(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	port := freePort(t)

	cmd := exec.Command(os.Args[0], "-datadir", dataDir, "-host", "127.0.0.1", "-port", strconv.Itoa(port))
	cmd.Env = childEnv(dir)
	cmd.Dir = dir
	var out lockedBuffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start the server: %v", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	stopped := false
	defer func() {
		if !stopped {
			_ = cmd.Process.Kill()
			<-exited
		}
		if t.Failed() {
			t.Logf("server output:\n%s", out.String())
		}
	}()

	// 1. It answers. Startup opens the databases and, with the race detector, takes a while.
	status := waitForStatus(t, port, exited)
	if status.Data.Version == "" || status.Data.GarceslabVersion == "" {
		t.Fatalf("status without versions: %+v", status.Data)
	}
	if status.Data.DataDir != dataDir {
		t.Fatalf("status data dir = %q, want the -datadir flag %q", status.Data.DataDir, dataDir)
	}

	// The modules' routes answer under /api/v1 (episodetags, S-08). A bad id needs no network.
	tags := get(t, fmt.Sprintf("http://127.0.0.1:%d/api/v1/anime/episode-tags/x", port))
	if want := `{"error":"strconv.Atoi: parsing \"x\": invalid syntax"}` + "\n"; tags.code != http.StatusInternalServerError || tags.body != want {
		t.Fatalf("episode tags with a bad id = %d %q, want 500 %q", tags.code, tags.body, want)
	}

	// A parked feature's routes are still there and answer 501 feature_parked (S-16a).
	parked := post(t, fmt.Sprintf("http://127.0.0.1:%d/api/v1/discord/presence/cancel", port))
	if want := `{"error":"Discord rich presence: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"; parked.code != http.StatusNotImplemented || parked.body != want {
		t.Fatalf("parked Discord route = %d %q, want 501 %q", parked.code, parked.body, want)
	}

	// The server answers while it is still finishing startup (RunEchoServer logs "started"
	// 100 ms after it listens); wait for that line, as someone reading the log would.
	started := fmt.Sprintf("Seanime started at http://127.0.0.1:%d", port)
	for deadline := time.Now().Add(30 * time.Second); !strings.Contains(out.String(), started); {
		if time.Now().After(deadline) {
			t.Fatalf("no %q in the output", started)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// 2. It stops cleanly on SIGTERM.
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("SIGTERM: %v", err)
	}
	select {
	case err := <-exited:
		stopped = true
		if err != nil {
			t.Fatalf("server exited with %v after SIGTERM, want exit code 0", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("server still running 30 s after SIGTERM")
	}

	// 3. The startup lines, in order, are in the log file written on the way out.
	logs, err := filepath.Glob(filepath.Join(dataDir, "logs", "seanime-*.log"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("log files = %v (%v), want exactly one", logs, err)
	}
	content, err := os.ReadFile(logs[0])
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	last := -1
	for _, line := range []string{
		// The log file writes "app: message" as "app > message".
		"app > Data directory: " + dataDir,
		fmt.Sprintf("app > Server Address: 127.0.0.1:%d", port),
		"app > " + started,
		"Received signal > terminated",
	} {
		i := strings.Index(text, line)
		if i < 0 {
			t.Fatalf("log file has no %q:\n%s", line, text)
		}
		if i < last {
			t.Fatalf("log line %q out of order:\n%s", line, text)
		}
		last = i
	}
	if strings.Contains(out.String(), "panic:") || strings.Contains(text, "panic:") {
		t.Fatalf("the server panicked:\n%s", out.String())
	}
}

type answer struct {
	code int
	body string
}

func get(t *testing.T, url string) answer {
	t.Helper()
	res, err := (&http.Client{Timeout: 10 * time.Second}).Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	body := new(bytes.Buffer)
	_, _ = body.ReadFrom(res.Body)
	return answer{code: res.StatusCode, body: body.String()}
}

func post(t *testing.T, url string) answer {
	t.Helper()
	res, err := (&http.Client{Timeout: 10 * time.Second}).Post(url, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer res.Body.Close()
	body := new(bytes.Buffer)
	_, _ = body.ReadFrom(res.Body)
	return answer{code: res.StatusCode, body: body.String()}
}

type statusAnswer struct {
	Data struct {
		Version          string `json:"version"`
		GarceslabVersion string `json:"garceslabVersion"`
		DataDir          string `json:"dataDir"`
	} `json:"data"`
}

func waitForStatus(t *testing.T, port int, exited <-chan error) statusAnswer {
	t.Helper()
	url := fmt.Sprintf("http://127.0.0.1:%d/api/v1/status", port)
	client := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(2 * time.Minute)
	var lastErr error
	for time.Now().Before(deadline) {
		select {
		case err := <-exited:
			t.Fatalf("server exited before answering: %v", err)
		default:
		}
		res, err := client.Get(url)
		if err == nil {
			body := new(bytes.Buffer)
			_, _ = body.ReadFrom(res.Body)
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				var s statusAnswer
				if err := json.Unmarshal(body.Bytes(), &s); err != nil {
					t.Fatalf("status is not JSON: %v: %s", err, body.String())
				}
				return s
			}
			lastErr = errors.New(res.Status + ": " + body.String())
		} else {
			lastErr = err
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("no answer from %s within 2 minutes: %v", url, lastErr)
	return statusAnswer{}
}
