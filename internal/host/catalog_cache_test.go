package host

import (
	"os"
	"path/filepath"
	"seanime/internal/core"
	"seanime/internal/modules/catalog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOpenCatalogCache: core.NewApp gets the catalog module's cache (catalog-cache.db in the
// data folder), and legacyDeps hands the same cache back to the catalog module. A cache that
// can't be opened is nil (a plain nil, so core sees "no catalog cache"), and the server starts
// without it.
func TestOpenCatalogCache(t *testing.T) {
	dir := t.TempDir()
	opened := openCatalogCache(dir)
	require.NotNil(t, opened)
	cache, ok := opened.(*catalog.Cache)
	require.True(t, ok)
	t.Cleanup(func() { _ = cache.Close() })
	assert.FileExists(t, filepath.Join(dir, "catalog-cache.db"))
	assert.Same(t, cache, catalogCacheOf(&core.App{CatalogCache: opened}))
	assert.Nil(t, catalogCacheOf(&core.App{}))

	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	assert.Nil(t, openCatalogCache(file), "a plain nil interface")
}
