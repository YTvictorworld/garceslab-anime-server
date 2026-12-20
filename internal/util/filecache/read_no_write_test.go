package filecache

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Regression test (#330): reading a bucket (GetAll, Range) rewrote its whole file every time,
// GetAll twice, so a read waited for the disk; under heavy disk use one rewrite took seconds.
// A read must not write the file unless it dropped expired entries. The file is made read-only
// here: a read that still rewrites it fails.
func TestReadingABucketDoesNotRewriteItsFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write a read-only file")
	}
	dir := filepath.Join(t.TempDir(), "cache")
	cacher, err := NewCacher(dir)
	require.NoError(t, err)
	perm := NewPermanentBucket("tags")
	require.NoError(t, cacher.SetPerm(perm, "collection-tags-nil", map[string]int{"a": 1}))

	file := filepath.Join(dir, "tags.cache")
	require.NoError(t, os.Chmod(file, 0o400))
	t.Cleanup(func() { _ = os.Chmod(file, 0o600) })

	all, err := GetAll[map[string]int](cacher, NewBucket("tags", 0))
	require.NoError(t, err, "GetAll rewrote the file")
	require.Equal(t, map[string]map[string]int{"collection-tags-nil": {"a": 1}}, all)

	seen := 0
	require.NoError(t, Range(cacher, NewBucket("tags", 0), func(string, map[string]int) bool {
		seen++
		return true
	}), "Range rewrote the file")
	require.Equal(t, 1, seen)
}

// Dropping expired entries is still saved: they don't come back once the cache is read again
// from its file.
func TestReadingABucketSavesTheExpiredEntriesItDropped(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	cacher, err := NewCacher(dir)
	require.NoError(t, err)
	bucket := NewBucket("short", time.Millisecond)
	require.NoError(t, cacher.Set(bucket, "old", "x"))
	require.NoError(t, cacher.SetPerm(NewPermanentBucket("short"), "kept", "y"))
	time.Sleep(5 * time.Millisecond)

	all, err := GetAll[string](cacher, bucket)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"kept": "y"}, all)

	reopened, err := NewCacher(dir)
	require.NoError(t, err)
	all, err = GetAll[string](reopened, bucket)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"kept": "y"}, all, "the expired entry came back from the file")
}
