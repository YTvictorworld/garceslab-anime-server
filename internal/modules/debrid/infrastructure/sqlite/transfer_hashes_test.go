package sqlite

// Characterization tests of the debrid_transfer_hashes table (written for the S-13 prerequisite,
// #202, in internal/database/db and internal/debrid/client; moved here with the table).

import (
	"seanime/internal/database/db"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestTransferHashes opens an empty app database with the module's table, as internal/host
// opens it (the module's models are passed as extra models).
func newTestTransferHashes(t *testing.T) *TransferHashes {
	t.Helper()
	database, err := db.NewDatabaseWithOptions(t.TempDir(), "debrid_test", util.NewLogger(), db.Options{Schemas: db.Schemas(db.OwnedModels{Owner: "debrid", Models: Models()})})
	require.NoError(t, err)
	return NewTransferHashes(database.Gorm())
}

// One row per provider and transfer.
func TestDebridTransferHashes(t *testing.T) {
	hashes := newTestTransferHashes(t)

	rows, err := hashes.GetDebridTransferHashes("premiumize")
	require.NoError(t, err)
	assert.Empty(t, rows)

	require.NoError(t, hashes.UpsertDebridTransferHash("premiumize", "tr-1", "aaa"))
	require.NoError(t, hashes.UpsertDebridTransferHash("premiumize", "tr-1", "bbb"))
	require.NoError(t, hashes.UpsertDebridTransferHash("other", "tr-1", "ccc"))

	rows, err = hashes.GetDebridTransferHashes("premiumize")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "tr-1", rows[0].TransferID)
	assert.Equal(t, "bbb", rows[0].Hash)
	assert.Equal(t, "premiumize", rows[0].Provider)

	require.NoError(t, hashes.DeleteDebridTransferHash("premiumize", "tr-1"))
	rows, err = hashes.GetDebridTransferHashes("premiumize")
	require.NoError(t, err)
	assert.Empty(t, rows)
	rows, err = hashes.GetDebridTransferHashes("other")
	require.NoError(t, err)
	assert.Len(t, rows, 1)
}

// The Premiumize hash store (was premiumizeHashStore in internal/debrid/client).
func TestHashStoreKeepsHashesInTheDatabase(t *testing.T) {
	hashes := newTestTransferHashes(t)
	store := NewHashStore(hashes, "premiumize")

	got, err := store.LoadAll()
	require.NoError(t, err)
	assert.Empty(t, got)

	store.Save("tr-1", "aaa")
	store.Save("tr-2", "bbb")
	store.Save("tr-1", "ccc") // the same transfer again replaces its hash
	// Another provider's rows are not Premiumize's.
	require.NoError(t, hashes.UpsertDebridTransferHash("other", "tr-3", "ddd"))

	got, err = store.LoadAll()
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"tr-1": "ccc", "tr-2": "bbb"}, got)

	store.Delete("tr-1")
	got, err = store.LoadAll()
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"tr-2": "bbb"}, got)

	rows, err := hashes.GetDebridTransferHashes("other")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "tr-3", rows[0].TransferID)
}

// The table keeps its name, columns and unique index after the move.
func TestTransferHashTableSchema(t *testing.T) {
	hashes := newTestTransferHashes(t)
	m := hashes.gormdb.Migrator()
	assert.True(t, m.HasTable("debrid_transfer_hashes"))
	for _, c := range []string{"id", "created_at", "updated_at", "provider", "transfer_id", "hash"} {
		assert.True(t, m.HasColumn(&DebridTransferHash{}, c), c)
	}
	assert.True(t, m.HasIndex(&DebridTransferHash{}, "idx_debrid_transfer_hash"))
}
