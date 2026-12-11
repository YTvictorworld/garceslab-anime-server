// Package filecache keeps the episode tags on disk: one JSON file per MyAnimeList anime in
// <data dir>/episode-tags (<mal id>.json). It is the application's Cache port.
package filecache

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"seanime/internal/modules/episodetags/domain"
	"strconv"
)

// Cache is a folder of cached tags. It doesn't lock: the application's Manager calls it under
// its own lock.
type Cache struct {
	dir string
}

// New returns the cache in dir (created on the first save).
func New(dir string) *Cache {
	return &Cache{dir: dir}
}

func (c *Cache) path(malID int) string {
	return filepath.Join(c.dir, strconv.Itoa(malID)+".json")
}

// Load returns the cached entry of malID. A missing file, a corrupt one or one for another
// anime gives nil and no error (it is fetched again and overwritten); a file that exists but
// can't be read gives the error.
func (c *Cache) Load(malID int) (*domain.Entry, error) {
	b, err := os.ReadFile(c.path(malID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var e domain.Entry
	if err := json.Unmarshal(b, &e); err != nil || e.MalID != malID {
		return nil, nil
	}
	if e.Episodes == nil {
		e.Episodes = map[int]domain.Kind{}
	}
	return &e, nil
}

// Save writes the entry to a temporary file and renames it over the old one, so a crash never
// leaves a half-written file.
func (c *Cache) Save(e *domain.Entry) error {
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(c.dir, strconv.Itoa(e.MalID)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after the rename
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, c.path(e.MalID))
}
