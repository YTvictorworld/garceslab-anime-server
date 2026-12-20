package sqlitex

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func openTestFile(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := Open(Memory, Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db.Gorm()
}

func versionsOf(t *testing.T, db *gorm.DB) map[string][]int {
	t.Helper()
	var rows []struct {
		Module  string
		Version int
	}
	require.NoError(t, db.Raw("SELECT module, version FROM schema_versions ORDER BY module, version").Scan(&rows).Error)
	out := map[string][]int{}
	for _, r := range rows {
		out[r.Module] = append(out[r.Module], r.Version)
	}
	return out
}

func countRuns(n *int, stmts ...string) func(tx *gorm.DB) error {
	return func(tx *gorm.DB) error {
		*n++
		return ExecAll(stmts...)(tx)
	}
}

// Each module's pending migrations run once, in order, and are recorded; a second Migrate runs
// nothing.
func TestMigrateRunsPendingMigrationsOnce(t *testing.T) {
	db := openTestFile(t)
	var a1, a2, b1 int
	schemas := []ModuleSchema{
		{Module: "a", Migrations: []Migration{
			{Version: 1, Name: "create", Apply: countRuns(&a1, `CREATE TABLE a (id INTEGER PRIMARY KEY)`)},
			{Version: 2, Name: "column", Apply: countRuns(&a2, `ALTER TABLE a ADD COLUMN v TEXT`)},
		}},
		{Module: "b", Migrations: []Migration{
			{Version: 1, Name: "create", Apply: countRuns(&b1, `CREATE TABLE b (a_id INTEGER REFERENCES a(id))`)},
		}},
	}
	require.NoError(t, Migrate(context.Background(), db, schemas...))
	require.NoError(t, Migrate(context.Background(), db, schemas...))
	assert.Equal(t, []int{1, 1, 1}, []int{a1, a2, b1})
	assert.Equal(t, map[string][]int{"a": {1, 2}, "b": {1}}, versionsOf(t, db))
	v, err := ModuleVersion(db, "a")
	require.NoError(t, err)
	assert.Equal(t, 2, v)

	// A new version added later runs alone.
	var a3 int
	schemas[0].Migrations = append(schemas[0].Migrations, Migration{Version: 3, Name: "index", Apply: countRuns(&a3, `CREATE INDEX ix_a_v ON a(v)`)})
	require.NoError(t, Migrate(context.Background(), db, schemas...))
	assert.Equal(t, []int{1, 1, 1, 1}, []int{a1, a2, a3, b1})
}

// A failing migration leaves nothing behind (its statements and its row roll back), and the
// next Migrate runs it again.
func TestMigrateRollsBackAFailedMigration(t *testing.T) {
	db := openTestFile(t)
	fail := true
	schema := ModuleSchema{Module: "a", Migrations: []Migration{{Version: 1, Name: "create", Apply: func(tx *gorm.DB) error {
		if err := tx.Exec(`CREATE TABLE a (id INTEGER)`).Error; err != nil {
			return err
		}
		if fail {
			return errors.New("boom")
		}
		return nil
	}}}}
	err := Migrate(context.Background(), db, schema)
	require.ErrorContains(t, err, "module a: migration 1 (create): boom")
	exists, err := TableExists(db, "a")
	require.NoError(t, err)
	assert.False(t, exists, "the table was rolled back")
	assert.Empty(t, versionsOf(t, db))

	fail = false
	require.NoError(t, Migrate(context.Background(), db, schema))
	assert.Equal(t, map[string][]int{"a": {1}}, versionsOf(t, db))
}

// A file recorded at a newer version than the build knows is refused.
func TestMigrateRefusesANewerFile(t *testing.T) {
	db := openTestFile(t)
	two := ModuleSchema{Module: "a", Migrations: []Migration{
		{Version: 1, Name: "one", Apply: ExecAll()},
		{Version: 2, Name: "two", Apply: ExecAll()},
	}}
	require.NoError(t, Migrate(context.Background(), db, two))
	one := ModuleSchema{Module: "a", Migrations: two.Migrations[:1]}
	require.ErrorContains(t, Migrate(context.Background(), db, one), "module a: the database is at schema version 2, newer than this build (1)")
}

// Version 1 is recorded without running when all its tables already exist (a file made before
// versioned migrations), runs when none exists, and some but not all is an error.
func TestMigrateAdoptsTheExistingTables(t *testing.T) {
	schema := func(runs *int) ModuleSchema {
		return ModuleSchema{
			Module:      "lib",
			Migrations:  []Migration{{Version: 1, Name: "snapshot", Apply: countRuns(runs, `CREATE TABLE x (id INTEGER)`, `CREATE TABLE y (id INTEGER)`)}},
			AdoptTables: []string{"x", "y"},
		}
	}
	t.Run("all exist", func(t *testing.T) {
		db := openTestFile(t)
		require.NoError(t, db.Exec(`CREATE TABLE x (id INTEGER)`).Error)
		require.NoError(t, db.Exec(`CREATE TABLE y (id INTEGER)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO x VALUES (7)`).Error)
		var runs int
		require.NoError(t, Migrate(context.Background(), db, schema(&runs)))
		assert.Zero(t, runs)
		assert.Equal(t, map[string][]int{"lib": {1}}, versionsOf(t, db))
		var n int
		require.NoError(t, db.Raw(`SELECT COUNT(*) FROM x`).Scan(&n).Error)
		assert.Equal(t, 1, n, "the data is untouched")
	})
	t.Run("none exists", func(t *testing.T) {
		db := openTestFile(t)
		var runs int
		require.NoError(t, Migrate(context.Background(), db, schema(&runs)))
		assert.Equal(t, 1, runs)
	})
	t.Run("some exist", func(t *testing.T) {
		db := openTestFile(t)
		require.NoError(t, db.Exec(`CREATE TABLE x (id INTEGER)`).Error)
		var runs int
		require.ErrorContains(t, Migrate(context.Background(), db, schema(&runs)), "module lib: some of its tables exist and some don't (missing: y)")
		assert.Zero(t, runs)
	})
}

// GORM's AutoMigrate works inside the migration's transaction: on a new file and on a file with
// an older form of the table (a missing column is added, the rows stay).
func TestAutoMigrateInsideAMigration(t *testing.T) {
	type Item struct {
		ID    uint `gorm:"primarykey"`
		Name  string
		Extra string
	}
	db := openTestFile(t)
	require.NoError(t, db.Exec(`CREATE TABLE items (id integer PRIMARY KEY AUTOINCREMENT, name text)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO items (name) VALUES ('kept')`).Error)
	schema := ModuleSchema{Module: "m", Migrations: []Migration{{Version: 1, Name: "snapshot", Apply: AutoMigrate(&Item{})}}}
	require.NoError(t, Migrate(context.Background(), db, schema))
	var got []Item
	require.NoError(t, db.Find(&got).Error)
	require.Len(t, got, 1)
	assert.Equal(t, "kept", got[0].Name)
	assert.True(t, db.Migrator().HasColumn(&Item{}, "extra"))
}

func TestMigrateValidatesTheSchemas(t *testing.T) {
	db := openTestFile(t)
	noop := ExecAll()
	for name, tc := range map[string]struct {
		schemas []ModuleSchema
		want    string
	}{
		"no name":       {[]ModuleSchema{{Migrations: []Migration{{Version: 1, Apply: noop}}}}, "without a module name"},
		"twice":         {[]ModuleSchema{{Module: "a", Migrations: []Migration{{Version: 1, Apply: noop}}}, {Module: "a", Migrations: []Migration{{Version: 1, Apply: noop}}}}, `module "a" has two schemas`},
		"empty":         {[]ModuleSchema{{Module: "a"}}, `module "a" has no migrations`},
		"gap":           {[]ModuleSchema{{Module: "a", Migrations: []Migration{{Version: 1, Apply: noop}, {Version: 3, Apply: noop}}}}, "has version 3, want 2"},
		"starts at two": {[]ModuleSchema{{Module: "a", Migrations: []Migration{{Version: 2, Apply: noop}}}}, "has version 2, want 1"},
		"no apply":      {[]ModuleSchema{{Module: "a", Migrations: []Migration{{Version: 1}}}}, "migration 1 has no Apply"},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorContains(t, Migrate(context.Background(), db, tc.schemas...), tc.want)
		})
	}
}

// Two processes starting on the same file at once (two handles here): each step runs once, the
// other waits for the write lock and then finds it done. Before the version was read inside the
// step's transaction, both ran the slow step and the second failed on the duplicate version row.
func TestMigrateFromTwoHandlesAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	opts := Options{BusyTimeout: 30 * time.Second}
	var runs atomic.Int32
	schema := ModuleSchema{Module: "a", Migrations: []Migration{
		{Version: 1, Name: "slow", Apply: func(tx *gorm.DB) error {
			runs.Add(1)
			time.Sleep(200 * time.Millisecond)
			return tx.Exec(`CREATE TABLE a (id INTEGER)`).Error
		}},
		{Version: 2, Name: "column", Apply: func(tx *gorm.DB) error {
			runs.Add(1)
			return tx.Exec(`ALTER TABLE a ADD COLUMN v TEXT`).Error
		}},
	}}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		db, err := Open(path, opts)
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = Migrate(context.Background(), db.Gorm(), schema)
		}()
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	assert.Equal(t, int32(2), runs.Load(), "each step ran once")
	db, err := Open(path, opts)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	assert.Equal(t, map[string][]int{"a": {1, 2}}, versionsOf(t, db.Gorm()))
}
