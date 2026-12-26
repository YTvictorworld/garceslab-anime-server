package ocr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// Tesseract runs the tesseract command (plan §5.3 step 5): `tesseract stdin stdout -l <lang>
// --psm 6 tsv`, one process at a time, on one thread (OMP_THREAD_LIMIT=1), at low priority
// (nice 10), with a time limit per image. Its output is capped; its stderr is never logged whole.
type Tesseract struct {
	// Path is the tesseract command ("" : "tesseract" from PATH).
	Path string
	// Timeout bounds one image (0: ImageTimeout).
	Timeout time.Duration

	mu sync.Mutex // one process at a time
}

const (
	// ImageTimeout is the time one image may take.
	ImageTimeout = 10 * time.Second
	// maxPNGBytes caps what is sent to tesseract (a prepared subtitle line is a few KB).
	maxPNGBytes = 8 << 20
	// maxOutputBytes caps what is read back.
	maxOutputBytes = 1 << 20
)

// ErrUnavailable means the tesseract command can't be run here.
var ErrUnavailable = errors.New("ocr: tesseract isn't available")

func (t *Tesseract) path() string {
	if t.Path != "" {
		return t.Path
	}
	return "tesseract"
}

// Available reports whether the command runs, with the language's data.
func (t *Tesseract) Available(ctx context.Context, lang string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, t.path(), "--list-langs").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	for _, l := range bytes.Split(out, []byte("\n")) {
		if string(bytes.TrimSpace(l)) == lang {
			return nil
		}
	}
	return fmt.Errorf("%w: no %q language data", ErrUnavailable, lang)
}

// Recognize returns tesseract's TSV for a prepared PNG.
func (t *Tesseract) Recognize(ctx context.Context, png []byte, lang string) (string, error) {
	if len(png) == 0 || len(png) > maxPNGBytes {
		return "", fmt.Errorf("ocr: image of %d bytes", len(png))
	}
	switch lang {
	case "eng", "fra", "spa":
	default:
		return "", fmt.Errorf("ocr: language %q", lang)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	timeout := t.Timeout
	if timeout <= 0 {
		timeout = ImageTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := []string{"stdin", "stdout", "-l", lang, "--psm", "6", "tsv"}
	name := t.path()
	if nice, err := exec.LookPath("nice"); err == nil {
		args = append([]string{"-n", "10", name}, args...)
		name = nice
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "OMP_THREAD_LIMIT=1")
	cmd.Stdin = bytes.NewReader(png)
	var stdout limitedBuffer
	stdout.limit = maxOutputBytes
	var stderr limitedBuffer
	stderr.limit = 4 << 10
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Its own process group, so the time limit also ends anything it started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("ocr: tesseract took over %s", timeout)
		}
		return "", fmt.Errorf("ocr: tesseract: %w (%s)", err, firstLine(stderr.String()))
	}
	return stdout.String(), nil
}

func firstLine(s string) string {
	if i := bytes.IndexByte([]byte(s), '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// limitedBuffer keeps at most limit bytes and drops the rest. It doesn't embed bytes.Buffer: its
// ReadFrom would let io.Copy (exec's output copy) past the limit.
type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.buf.Len(); room > 0 {
		if len(p) > room {
			b.buf.Write(p[:room])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string { return b.buf.String() }
