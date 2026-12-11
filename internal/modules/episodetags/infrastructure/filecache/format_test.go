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

// The cache files must stay byte-compatible across versions. The fixtures in testdata/ were
// written by the code before the file format had its own type:
//   - 20.json: Naruto, fetched from Tenrai by the server image built from main (66b79a97), copied
//     from its <data dir>/episode-tags folder as it was;
//   - 99999999.json: a "not on MyAnimeList" entry, saved by that same code's Cache.Save.

func TestLoadsFilesWrittenByEarlierVersions(t *testing.T) {
	c := New("testdata")

	e, err := c.Load(20)
	require.NoError(t, err)
	require.NotNil(t, e)
	assert.Equal(t, 20, e.MalID)
	assert.Equal(t, "tenrai", e.Source)
	assert.False(t, e.NotFound)
	assert.True(t, e.FetchedAt.Equal(time.Date(2026, 12, 11, 5, 3, 37, 129495174, time.UTC)))
	require.Len(t, e.Episodes, 220)
	assert.Equal(t, domain.KindCanon, e.Episodes[1])
	assert.Equal(t, domain.KindFiller, e.Episodes[101])
	assert.Equal(t, domain.KindRecap, e.Episodes[26])
	kinds := map[domain.Kind]int{}
	for _, k := range e.Episodes {
		kinds[k]++
	}
	assert.Equal(t, map[domain.Kind]int{domain.KindCanon: 130, domain.KindFiller: 89, domain.KindRecap: 1}, kinds)

	nf, err := c.Load(99999999)
	require.NoError(t, err)
	require.NotNil(t, nf)
	assert.True(t, nf.NotFound)
	assert.Equal(t, "tenrai", nf.Source)
	assert.NotNil(t, nf.Episodes)
	assert.Empty(t, nf.Episodes)
}

// Loading a file and saving it again writes exactly the same bytes.
func TestSavesTheSameBytesAsEarlierVersions(t *testing.T) {
	dir := t.TempDir()
	for _, malID := range []int{20, 99999999} {
		e, err := New("testdata").Load(malID)
		require.NoError(t, err)
		require.NoError(t, New(dir).Save(e))

		name := filepath.Base(New(dir).path(malID))
		want, err := os.ReadFile(filepath.Join("testdata", name))
		require.NoError(t, err)
		got, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		assert.Equal(t, string(want), string(got), name)
	}
}

// An entry built in the code (not loaded) is written in the same shape, a nil episodes map
// included ("episodes":null, as before).
func TestSavesTheFieldsInTheirOrder(t *testing.T) {
	dir := t.TempDir()
	c := New(dir)
	at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	require.NoError(t, c.Save(&domain.Entry{MalID: 1, FetchedAt: at, Source: "jikan", Episodes: map[int]domain.Kind{2: domain.KindMixed, 10: domain.KindFiller, 1: domain.KindCanon}}))
	require.NoError(t, c.Save(&domain.Entry{MalID: 2, FetchedAt: at}))
	b1, _ := os.ReadFile(filepath.Join(dir, "1.json"))
	b2, _ := os.ReadFile(filepath.Join(dir, "2.json"))
	assert.Equal(t, `{"malId":1,"fetchedAt":"2026-11-01T12:00:00Z","source":"jikan","episodes":{"1":"canon","10":"filler","2":"mixed"}}`, string(b1))
	assert.Equal(t, `{"malId":2,"fetchedAt":"2026-11-01T12:00:00Z","episodes":null}`, string(b2))
}
