// Package buildcheck checks the files deployed with the subtitle translation's language model
// container (deploy/llm, not part of the server binary): the CUDA shim still builds.
package buildcheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The shim builds as a shared library with a plain C compiler (skipped where there is none).
func TestBlockSyncShimBuilds(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler")
	}
	out := filepath.Join(t.TempDir(), "libblocksync.so")
	cmd := exec.Command(cc, "-O2", "-Wall", "-Werror", "-shared", "-fPIC", "-o", out, filepath.Join("..", "blocksync.c"), "-ldl")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, b)
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 {
		t.Fatalf("no library: %v", err)
	}
}
