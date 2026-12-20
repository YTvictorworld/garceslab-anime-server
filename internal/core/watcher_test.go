package core

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"seanime/internal/database/models"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The library size is written by UpdateLibrarySize (at startup and on every settings save, in a
// goroutine) while the library collection and Nakama read it for their stats. Run with -race:
// before the fix the size was a plain field written and read without a lock.
func TestLibrarySizeUpdateAndReadDoNotRace(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Show - 01.mkv"), make([]byte, 1000), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Show - 02.mkv"), make([]byte, 234), 0o644))

	logger := zerolog.Nop()
	a := &App{Logger: &logger}
	a.SetSettings(&models.Settings{Library: &models.LibrarySettings{LibraryPath: dir}})

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			a.UpdateLibrarySize(false)
		}()
		go func() {
			defer wg.Done()
			for range 50 {
				if s := a.LibrarySize(); s != 0 {
					assert.Equal(t, uint64(1234), s)
				}
			}
		}()
	}
	wg.Wait()
	require.Equal(t, uint64(1234), a.LibrarySize())
}
