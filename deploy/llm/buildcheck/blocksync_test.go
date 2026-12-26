// Package buildcheck checks the files deployed with the subtitle translation's language model
// container (deploy/llm, not part of the server binary): the CUDA shim still builds.
package buildcheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// The example llama-swap.yaml keeps what the test server measured on a 4 GB laptop GPU.
func TestExampleConfigFitsA4GBLaptopGPU(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "llama-swap.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"Qwen3-4B-Instruct-2507-IQ4_XS.gguf", "-c 8192", "-np 1", "--poll 0", "LD_PRELOAD=/config/libblocksync.so", "equilibrado:"} {
		if !strings.Contains(s, want) {
			t.Errorf("llama-swap.yaml lacks %q", want)
		}
	}
	for _, line := range strings.Split(s, "\n") {
		if cmd := strings.TrimSpace(line); strings.HasPrefix(cmd, "cmd:") && (strings.Contains(cmd, "-np 2") || strings.Contains(cmd, "-c 16384")) {
			t.Error("16384 tokens in 2 slots doesn't fit a 4 GB GPU")
		}
	}
}

// The shim carries the project's license and checks each CUDA call it makes.
func TestBlockSyncShimHeader(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "blocksync.c"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"SPDX-License-Identifier: GPL-3.0", "GNU General Public License", "int g = cg(&d, i);", "inherited by every child process"} {
		if !strings.Contains(s, want) {
			t.Errorf("blocksync.c lacks %q", want)
		}
	}
}
