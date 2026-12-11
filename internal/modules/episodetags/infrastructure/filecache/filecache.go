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
	"time"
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

// fileEntry is the format of a cache file. It must stay readable by older and newer versions:
// changing a field name, its tag or the field order changes the files on disk (the test with
// the fixtures in testdata/ fails then).
type fileEntry struct {
	MalID     int       `json:"malId"`
	FetchedAt time.Time `json:"fetchedAt"`
	Source    string    `json:"source,omitempty"`
	// NotFound is true when the providers answered 404 (the anime isn't on MAL).
	NotFound bool `json:"notFound,omitempty"`
	// Episodes maps the MAL episode number to "canon", "filler", "recap" or "mixed".
	Episodes map[int]string `json:"episodes"`
}

func toFile(e *domain.Entry) fileEntry {
	f := fileEntry{MalID: e.MalID, FetchedAt: e.FetchedAt, Source: e.Source, NotFound: e.NotFound}
	if e.Episodes != nil {
		f.Episodes = make(map[int]string, len(e.Episodes))
		for n, k := range e.Episodes {
			f.Episodes[n] = string(k)
		}
	}
	return f
}

func (f fileEntry) toDomain() *domain.Entry {
	e := &domain.Entry{MalID: f.MalID, FetchedAt: f.FetchedAt, Source: f.Source, NotFound: f.NotFound,
		Episodes: make(map[int]domain.Kind, len(f.Episodes))}
	for n, k := range f.Episodes {
		e.Episodes[n] = domain.Kind(k)
	}
	return e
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
	var f fileEntry
	if err := json.Unmarshal(b, &f); err != nil || f.MalID != malID {
		return nil, nil
	}
	return f.toDomain(), nil // a missing episodes map is loaded as an empty one
}

// Save writes the entry to a temporary file and renames it over the old one, so a crash never
// leaves a half-written file.
func (c *Cache) Save(e *domain.Entry) error {
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(toFile(e))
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
