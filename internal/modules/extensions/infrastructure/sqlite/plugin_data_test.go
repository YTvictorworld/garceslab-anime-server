package sqlite

import (
	"seanime/internal/database/models"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPluginDataStore(t *testing.T) {
	database := testutil.NewTestEnv(t).MustNewDatabase(util.NewLogger())
	store := PluginDataStore{}

	_, found, err := store.Get(database, "a")
	require.NoError(t, err)
	require.False(t, found, "no row yet")

	row := &models.PluginData{PluginID: "a", Data: []byte(`{}`)}
	require.NoError(t, store.Create(database, row))
	require.NoError(t, store.Create(database, &models.PluginData{PluginID: "b", Data: []byte(`{"x":1}`)}))

	row.Data = []byte(`{"k":"v"}`)
	require.NoError(t, store.Save(database, row))
	got, found, err := store.Get(database, "a")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, `{"k":"v"}`, string(got.Data))

	require.NoError(t, store.DeleteAll(database, "a"))
	_, found, err = store.Get(database, "a")
	require.NoError(t, err)
	require.False(t, found)
	_, found, err = store.Get(database, "b")
	require.NoError(t, err)
	require.True(t, found, "other plugins' rows stay")
}
