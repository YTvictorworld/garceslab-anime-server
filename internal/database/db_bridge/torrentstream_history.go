package db_bridge

import (
	"seanime/internal/database/db"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
)

// The torrent stream history's queries are the playback module's table code since refactor step
// S-19 (c) (internal/modules/playback/infrastructure/sqlite); these keep the old calls.

func GetTorrentstreamHistory(db *db.Database, mId int) (*hibiketorrent.AnimeTorrent, *hibiketorrent.BatchEpisodeFiles, error) {
	return db.GetTorrentstreamHistory(mId)
}

func InsertTorrentstreamHistory(db *db.Database, mId int, torrent *hibiketorrent.AnimeTorrent, files *hibiketorrent.BatchEpisodeFiles) error {
	return db.InsertTorrentstreamHistory(mId, torrent, files)
}

func DeleteTorrentstreamHistory(db *db.Database, mId int) error {
	return db.DeleteTorrentstreamHistory(mId)
}
