package filecache

import (
	"os"
	"path/filepath"
	"seanime/internal/modules/episodetags/domain"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveThenLoad(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "episode-tags") // created on the first save
	c := New(dir)
	e := &domain.Entry{MalID: 269, FetchedAt: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC), Source: "tenrai",
		Episodes: map[int]domain.Kind{1: domain.KindCanon, 33: domain.KindFiller, 110: domain.KindRecap}}
	require.NoError(t, c.Save(e))

	// The file format is what earlier versions wrote, so existing caches keep working.
	b, err := os.ReadFile(filepath.Join(dir, "269.json"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"malId":269,"fetchedAt":"2026-11-01T12:00:00Z","source":"tenrai","episodes":{"1":"canon","33":"filler","110":"recap"}}`, string(b))

	// A new cache on the same folder reads it back.
	got, err := New(dir).Load(269)
	require.NoError(t, err)
	assert.Equal(t, e.MalID, got.MalID)
	assert.True(t, e.FetchedAt.Equal(got.FetchedAt))
	assert.Equal(t, e.Source, got.Source)
	assert.Equal(t, e.Episodes, got.Episodes)

	// No temporary files are left behind.
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, files, 1)
}

func TestLoadWithoutUsableFile(t *testing.T) {
	dir := t.TempDir()
	c := New(dir)

	got, err := c.Load(1)
	assert.NoError(t, err, "missing file")
	assert.Nil(t, got)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "2.json"), []byte("{not json"), 0o644))
	got, err = c.Load(2)
	assert.NoError(t, err, "corrupt file")
	assert.Nil(t, got)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "3.json"), []byte(`{"malId":4,"episodes":{}}`), 0o644))
	got, err = c.Load(3)
	assert.NoError(t, err, "file of another anime")
	assert.Nil(t, got)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "5.json"), []byte(`{"malId":5,"notFound":true}`), 0o644))
	got, err = c.Load(5)
	require.NoError(t, err)
	assert.True(t, got.NotFound)
	assert.NotNil(t, got.Episodes, "a missing episodes map is loaded as an empty one")

	require.NoError(t, os.Mkdir(filepath.Join(dir, "6.json"), 0o755))
	_, err = c.Load(6)
	assert.Error(t, err, "a file that can't be read")
}
