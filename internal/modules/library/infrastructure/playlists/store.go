package playlists

import (
	"seanime/internal/database/db"
	anime "seanime/internal/library/entries"
)

// Store is the playlists' queries over seanime.db as an anime.PlaylistStore (refactor step
// S-17d: the queries moved here from internal/database/db_bridge, unchanged).
type Store struct {
	db *db.Database
}

var _ anime.PlaylistStore = (*Store)(nil)

// NewStore returns the playlist queries on the app database.
func NewStore(database *db.Database) *Store {
	return &Store{db: database}
}

func (s *Store) GetPlaylists() ([]*anime.Playlist, error)     { return GetPlaylists(s.db) }
func (s *Store) GetPlaylist(id uint) (*anime.Playlist, error) { return GetPlaylist(s.db, id) }
func (s *Store) SavePlaylist(p *anime.Playlist) error         { return SavePlaylist(s.db, p) }
func (s *Store) UpdatePlaylist(p *anime.Playlist) error       { return UpdatePlaylist(s.db, p) }
func (s *Store) DeletePlaylist(id uint) error                 { return DeletePlaylist(s.db, id) }
