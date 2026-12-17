package catalogcache

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// FileName is L2's database file, in the server's data folder. It is only a cache: deleting it
// while the server is stopped is safe (it is created again, empty, and fills up again); if it is
// deleted while the server runs, the table is created again on the next read or write.
const FileName = "catalog-cache.db"

// dsnPragmas are applied on every new connection by the glebarez/modernc driver, which reads
// only the `_pragma=` form (the mattn-style `_journal_mode=WAL` options are ignored, #177).
const dsnPragmas = "_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"

// schemaVersion is stored in PRAGMA user_version. A file with another version (an older or
// newer layout, or a file from before the version was kept) has its table dropped and created
// again: it only holds copies of AniList answers. Bump it when the table changes.
const schemaVersion = 2

// schemaSQL is catalog-cache.db's only table, and the schema version. Times are Unix milliseconds. The value is the JSON
// of the AniList answer, stored as a BLOB so LENGTH(value) is its size in bytes.
func schemaSQL() string {
	return fmt.Sprintf(`
CREATE TABLE IF NOT EXISTS catalog_cache (
	bucket      TEXT    NOT NULL,
	key         TEXT    NOT NULL,
	value       BLOB    NOT NULL,
	fetched_at  INTEGER NOT NULL,
	expires_at  INTEGER NOT NULL,
	hits        INTEGER NOT NULL DEFAULT 0,
	last_hit_at INTEGER,
	PRIMARY KEY (bucket, key)
);
CREATE INDEX IF NOT EXISTS catalog_cache_expires_at ON catalog_cache (expires_at);
CREATE INDEX IF NOT EXISTS catalog_cache_last_used ON catalog_cache (MAX(COALESCE(last_hit_at, 0), fetched_at));
PRAGMA user_version = %d;
`, schemaVersion)
}

// lastUsed is the "least recently used" order of the size bound (the index above).
const lastUsed = `MAX(COALESCE(last_hit_at, 0), fetched_at)`

// disk is L2: the catalog_cache table of catalog-cache.db.
type disk struct {
	db   *sql.DB
	path string
}

// openDisk opens (or creates) <dataDir>/catalog-cache.db. An empty dataDir opens an in-memory
// database (tests). A file with another schema version gets its table created again
// (migrate); a file SQLite can't use at all (corrupt, not a database) is deleted and created
// again. Either way only copies of AniList answers are lost.
func openDisk(dataDir string) (*disk, error) {
	if dataDir == "" {
		return openDiskPath(":memory:")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("catalog cache: create data dir: %w", err)
	}
	path := filepath.Join(dataDir, FileName)
	d, err := openDiskPath(path)
	if err == nil {
		return d, nil
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Remove(p)
	}
	d, err2 := openDiskPath(path)
	if err2 != nil {
		return nil, errors.Join(err, err2)
	}
	return d, nil
}

func openDiskPath(path string) (*disk, error) {
	gdb, err := gorm.Open(sqlite.Open(path+"?"+dsnPragmas), &gorm.Config{
		Logger:                 gormlogger.Discard,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, fmt.Errorf("catalog cache: open %s: %w", path, err)
	}
	db, err := gdb.DB()
	if err != nil {
		return nil, err
	}
	if path == ":memory:" {
		db.SetMaxOpenConns(1) // every connection to ":memory:" is another database
	} else {
		db.SetMaxOpenConns(4)
		db.SetMaxIdleConns(2)
		db.SetConnMaxLifetime(time.Hour)
	}
	d := &disk{db: db, path: path}
	if err := d.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("catalog cache: create table: %w", err)
	}
	return d, nil
}

// migrate creates the table, dropping it first when the file has another schema version.
func (d *disk) migrate(ctx context.Context) error {
	var version int
	if err := d.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version != schemaVersion {
		if _, err := d.db.ExecContext(ctx, `DROP TABLE IF EXISTS catalog_cache`); err != nil {
			return err
		}
	}
	_, err := d.db.ExecContext(ctx, schemaSQL())
	return err
}

// withTable runs fn; if the table is gone (the file was deleted while the server runs, and a new
// connection opened a new, empty file), it creates the table and runs fn once more.
func (d *disk) withTable(ctx context.Context, fn func() error) error {
	err := fn()
	if err != nil && strings.Contains(err.Error(), "no such table") {
		if merr := d.migrate(ctx); merr != nil {
			return errors.Join(err, merr)
		}
		err = fn()
	}
	return err
}

func (d *disk) close() error { return d.db.Close() }

// get returns the row of (bucket, key) if it expired after oldest: fresh, or expired but still
// inside the stale window (rows past it are never served, even before the cleanup deletes them).
func (d *disk) get(ctx context.Context, bucket, key string, oldest time.Time) (entry, bool, error) {
	var value []byte
	var fetched, expires int64
	err := d.withTable(ctx, func() error {
		return d.db.QueryRowContext(ctx,
			`SELECT value, fetched_at, expires_at FROM catalog_cache WHERE bucket = ? AND key = ? AND expires_at >= ?`,
			bucket, key, oldest.UnixMilli()).
			Scan(&value, &fetched, &expires)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return entry{}, false, nil
	}
	if err != nil {
		return entry{}, false, err
	}
	return entry{value: value, fetchedAt: time.UnixMilli(fetched), expiresAt: time.UnixMilli(expires)}, true, nil
}

// put writes the answer of (bucket, key); a new answer keeps the hit counter of the old one.
func (d *disk) put(ctx context.Context, bucket, key string, e entry) error {
	return d.withTable(ctx, func() error {
		_, err := d.db.ExecContext(ctx, `
INSERT INTO catalog_cache (bucket, key, value, fetched_at, expires_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (bucket, key) DO UPDATE SET value = excluded.value, fetched_at = excluded.fetched_at, expires_at = excluded.expires_at`,
			bucket, key, e.value, e.fetchedAt.UnixMilli(), e.expiresAt.UnixMilli())
		return err
	})
}

// hit is a batch of hits of one row, counted in memory.
type hit struct {
	bucket, key string
	count       int64
	last        time.Time
}

// addHits adds counted hits to the rows (rows that are gone are skipped).
func (d *disk) addHits(ctx context.Context, hits []hit) error {
	if len(hits) == 0 {
		return nil
	}
	return d.withTable(ctx, func() error { return d.addHitsOnce(ctx, hits) })
}

func (d *disk) addHitsOnce(ctx context.Context, hits []hit) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx,
		`UPDATE catalog_cache SET hits = hits + ?, last_hit_at = MAX(COALESCE(last_hit_at, 0), ?) WHERE bucket = ? AND key = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, h := range hits {
		if _, err := stmt.ExecContext(ctx, h.count, h.last.UnixMilli(), h.bucket, h.key); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// cleanup deletes the answers that expired more than staleFor ago, then the least recently
// used ones while the JSON kept is above maxBytes. It returns how many rows it deleted.
func (d *disk) cleanup(ctx context.Context, now time.Time, staleFor time.Duration, maxBytes int64) (int64, error) {
	var deleted int64
	err := d.withTable(ctx, func() error {
		res, err := d.db.ExecContext(ctx, `DELETE FROM catalog_cache WHERE expires_at < ?`, now.Add(-staleFor).UnixMilli())
		if err != nil {
			return err
		}
		deleted, _ = res.RowsAffected()
		if maxBytes <= 0 {
			return nil
		}
		n, err := d.trim(ctx, maxBytes)
		deleted += n
		return err
	})
	return deleted, err
}

// trim deletes the least recently used rows until the values fit in maxBytes. The total is
// computed once; the rows to delete are picked in one pass in least recently used order.
func (d *disk) trim(ctx context.Context, maxBytes int64) (int64, error) {
	var total int64
	if err := d.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(LENGTH(value)), 0) FROM catalog_cache`).Scan(&total); err != nil {
		return 0, err
	}
	if total <= maxBytes {
		return 0, nil
	}
	rows, err := d.db.QueryContext(ctx, `SELECT rowid, LENGTH(value) FROM catalog_cache ORDER BY `+lastUsed)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for total > maxBytes && rows.Next() {
		var id, size int64
		if err := rows.Scan(&id, &size); err != nil {
			_ = rows.Close()
			return 0, err
		}
		ids = append(ids, id)
		total -= size
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, err
	}
	var deleted int64
	for len(ids) > 0 {
		batch := ids[:min(len(ids), 500)]
		ids = ids[len(batch):]
		args := make([]any, len(batch))
		for i, id := range batch {
			args[i] = id
		}
		res, err := d.db.ExecContext(ctx, `DELETE FROM catalog_cache WHERE rowid IN (?`+strings.Repeat(",?", len(batch)-1)+`)`, args...)
		if err != nil {
			return deleted, err
		}
		n, _ := res.RowsAffected()
		deleted += n
	}
	return deleted, nil
}

// count returns how many answers it holds, and how many of them are expired at now.
func (d *disk) count(ctx context.Context, now time.Time) (rows, expired int64, err error) {
	err = d.withTable(ctx, func() error {
		return d.db.QueryRowContext(ctx,
			`SELECT COUNT(*), COALESCE(SUM(CASE WHEN expires_at < ? THEN 1 ELSE 0 END), 0) FROM catalog_cache`, now.UnixMilli()).
			Scan(&rows, &expired)
	})
	return rows, expired, err
}
