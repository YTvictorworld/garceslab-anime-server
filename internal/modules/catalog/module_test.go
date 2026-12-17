package catalog

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestModuleRunsTheCatalogCache: OpenCache creates catalog-cache.db in the data folder; the
// module runs its cleanup between Start and Stop, closes it on Stop and shows its counters.
func TestModuleRunsTheCatalogCache(t *testing.T) {
	dir := t.TempDir()
	cache, err := OpenCache(dir, zerolog.Nop())
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "catalog-cache.db"), cache.Path())

	m := New(Deps{Cache: cache})
	require.NoError(t, m.Start(context.Background()))
	stats, ok := m.CacheStats()
	assert.True(t, ok)
	assert.Zero(t, stats.DiskRows)
	require.NoError(t, m.Stop(context.Background()))
	require.NoError(t, cache.Close(), "already closed: nothing to do")

	without := New(Deps{})
	require.NoError(t, without.Start(context.Background()))
	_, ok = without.CacheStats()
	assert.False(t, ok)
	require.NoError(t, without.Stop(context.Background()))
}
