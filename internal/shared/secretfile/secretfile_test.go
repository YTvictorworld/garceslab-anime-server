package secretfile

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTheSecretIsCreatedOnceAndReused(t *testing.T) {
	dir := t.TempDir()
	first, err := LoadOrCreate(dir, "client-identity.secret")
	require.NoError(t, err)
	require.Len(t, first, 64)

	again, err := LoadOrCreate(dir, "client-identity.secret")
	require.NoError(t, err)
	require.Equal(t, first, again, "read back on the next start")

	info, err := os.Stat(filepath.Join(dir, "client-identity.secret"))
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "no temporary file left behind")
}

func TestAnEmptyOrShortFileIsReplaced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s")
	require.NoError(t, os.WriteFile(path, []byte("short\n"), 0o600))
	got, err := LoadOrCreate(dir, "s")
	require.NoError(t, err)
	require.Len(t, got, 64)
	again, err := LoadOrCreate(dir, "s")
	require.NoError(t, err)
	require.Equal(t, got, again)
}

func TestWithoutADirectoryTheSecretIsKeptNowhere(t *testing.T) {
	a, err := LoadOrCreate("", "s")
	require.NoError(t, err)
	b, err := LoadOrCreate("", "s")
	require.NoError(t, err)
	require.NotEqual(t, a, b)
}

func TestASymlinkIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "elsewhere")
	require.NoError(t, os.WriteFile(target, []byte(strings.Repeat("a", 64)), 0o600))
	require.NoError(t, os.Symlink(target, filepath.Join(dir, "s")))
	_, err := LoadOrCreate(dir, "s")
	require.Error(t, err)
}

func TestAFileReadableByOthersIsRestricted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix permissions")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "s")
	want := strings.Repeat("b", 64)
	require.NoError(t, os.WriteFile(path, []byte(want+"\n"), 0o644))
	require.NoError(t, os.Chmod(path, 0o644))
	got, err := LoadOrCreate(dir, "s")
	require.NoError(t, err)
	require.Equal(t, want, got, "kept, not replaced")
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}
