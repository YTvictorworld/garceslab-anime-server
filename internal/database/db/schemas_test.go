package db

import (
	"path/filepath"
	"testing"

	"seanime/internal/shared/sqlitex"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type s20ItemV1 struct {
	ID   uint `gorm:"primarykey"`
	Name string
}

func (s20ItemV1) TableName() string { return "s20_items" }

type s20ItemV2 struct {
	ID    uint `gorm:"primarykey"`
	Name  string
	Extra string
}

func (s20ItemV2) TableName() string { return "s20_items" }

// A model that gains a field after its owner's version 1 was recorded: the next start adds the
// column on that file too (the additive AutoMigrate of every start), without a new version, as a
// new file gets it. Without it the install would fail with "no such column".
func TestANewModelFieldReachesAFileWithVersion1Recorded(t *testing.T) {
	t.Setenv("TEST_ENV", "")
	logger := zerolog.Nop()
	dir := t.TempDir()
	first, err := NewDatabaseWithOptions(dir, "seanime", &logger, Options{Models: []OwnedModels{{Owner: "s20test", Models: []any{&s20ItemV1{}}}}})
	require.NoError(t, err)
	require.NoError(t, first.Gorm().Create(&s20ItemV1{Name: "kept"}).Error)
	v, err := sqlitex.ModuleVersion(first.Gorm(), "s20test")
	require.NoError(t, err)
	require.Equal(t, 1, v)
	closeTestDB(t, first)

	next, err := NewDatabaseWithOptions(dir, "seanime", &logger, Options{Models: []OwnedModels{{Owner: "s20test", Models: []any{&s20ItemV2{}}}}})
	require.NoError(t, err)
	t.Cleanup(func() { closeTestDB(t, next) })
	assert.True(t, next.Gorm().Migrator().HasColumn(&s20ItemV2{}, "extra"), "the new column is added")
	var items []s20ItemV2
	require.NoError(t, next.Gorm().Find(&items).Error)
	require.Len(t, items, 1)
	assert.Equal(t, "kept", items[0].Name)
	assert.FileExists(t, filepath.Join(dir, "seanime.db"))
}

// Every model of this package is in both lists (by owner, and in the old AutoMigrate order).
func TestLegacyModelListsMatch(t *testing.T) {
	var byOwner []any
	for _, o := range legacyModels() {
		byOwner = append(byOwner, o.Models...)
	}
	assert.ElementsMatch(t, byOwner, legacyAutoMigrateList())
}

func closeTestDB(t *testing.T, d *Database) {
	t.Helper()
	sqlDB, err := d.Gorm().DB()
	require.NoError(t, err)
	_ = sqlDB.Close()
}
