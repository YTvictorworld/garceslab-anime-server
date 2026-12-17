package catalogcache

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// FileName is L2's database file, in the server's data folder. It is only a cache: deleting it
// is safe (it is created again, empty, and fills up again).
const FileName = "catalog-cache.db"

// dsnPragmas are applied on every new connection by the glebarez/modernc driver, which reads
// only the `_pragma=` form (the mattn-style `_journal_mode=WAL` options are ignored, #177).
const dsnPragmas = "_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"

// schema is catalog-cache.db's only table. Times are Unix milliseconds. The value is the JSON
// of the AniList answer.
const schema = `
CREATE TABLE IF NOT EXISTS catalog_cache (
	bucket      TEXT    NOT NULL,
	key         TEXT    NOT NULL,
	value       TEXT    NOT NULL,
	fetched_at  INTEGER NOT NULL,
	expires_at  INTEGER NOT NULL,
	hits        INTEGER NOT NULL DEFAULT 0,
	last_hit_at INTEGER,
	PRIMARY KEY (bucket, key)
);
CREATE INDEX IF NOT EXISTS catalog_cache_expires_at ON catalog_cache (expires_at);
CREATE INDEX IF NOT EXISTS catalog_cache_last_used ON catalog_cache (COALESCE(last_hit_at, fetched_at));
`

// disk is L2: the catalog_cache table of catalog-cache.db.
type disk struct {
	db   *sql.DB
	path string
}

// openDisk opens (or creates) <dataDir>/catalog-cache.db. An empty dataDir opens an in-memory
// database (tests). A file that can't be opened as a cache (corrupt, another schema) is
// deleted and created again: it only holds copies of AniList answers.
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
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("catalog cache: create table: %w", err)
	}
	return &disk{db: db, path: path}, nil
}

func (d *disk) close() error { return d.db.Close() }

// get returns the row of (bucket, key), expired or not.
func (d *disk) get(ctx context.Context, bucket, key string) (entry, bool, error) {
	var value string
	var fetched, expires int64
	err := d.db.QueryRowContext(ctx,
		`SELECT value, fetched_at, expires_at FROM catalog_cache WHERE bucket = ? AND key = ?`, bucket, key).
		Scan(&value, &fetched, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return entry{}, false, nil
	}
	if err != nil {
		return entry{}, false, err
	}
	return entry{value: []byte(value), fetchedAt: time.UnixMilli(fetched), expiresAt: time.UnixMilli(expires)}, true, nil
}

// put writes the answer of (bucket, key); a new answer keeps the hit counter of the old one.
func (d *disk) put(ctx context.Context, bucket, key string, e entry) error {
	_, err := d.db.ExecContext(ctx, `
INSERT INTO catalog_cache (bucket, key, value, fetched_at, expires_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (bucket, key) DO UPDATE SET value = excluded.value, fetched_at = excluded.fetched_at, expires_at = excluded.expires_at`,
		bucket, key, string(e.value), e.fetchedAt.UnixMilli(), e.expiresAt.UnixMilli())
	return err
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
	res, err := d.db.ExecContext(ctx, `DELETE FROM catalog_cache WHERE expires_at < ?`, now.Add(-staleFor).UnixMilli())
	if err != nil {
		return 0, err
	}
	deleted, _ := res.RowsAffected()
	if maxBytes <= 0 {
		return deleted, nil
	}
	for {
		var total sql.NullInt64
		if err := d.db.QueryRowContext(ctx, `SELECT SUM(LENGTH(value)) FROM catalog_cache`).Scan(&total); err != nil {
			return deleted, err
		}
		if total.Int64 <= maxBytes {
			return deleted, nil
		}
		res, err := d.db.ExecContext(ctx, `DELETE FROM catalog_cache WHERE rowid IN (
SELECT rowid FROM catalog_cache ORDER BY COALESCE(last_hit_at, fetched_at) LIMIT 50)`)
		if err != nil {
			return deleted, err
		}
		n, _ := res.RowsAffected()
		deleted += n
		if n == 0 {
			return deleted, nil
		}
	}
}

// count returns how many answers it holds, and how many of them are expired at now.
func (d *disk) count(ctx context.Context, now time.Time) (rows, expired int64, err error) {
	err = d.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(CASE WHEN expires_at < ? THEN 1 ELSE 0 END), 0) FROM catalog_cache`, now.UnixMilli()).
		Scan(&rows, &expired)
	return rows, expired, err
}
