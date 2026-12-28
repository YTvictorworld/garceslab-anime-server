package playback

import (
	"seanime/internal/database/models"
	playbacksqlite "seanime/internal/modules/playback/infrastructure/sqlite"
	sharedsettings "seanime/internal/shared/settings"
	"seanime/internal/shared/sqlitex"

	"github.com/rs/zerolog"
)

// SeanimeDBTables are the playback module's tables in seanime.db, by owner, in the order the
// server always migrated them, with the owners' versioned migrations (refactor step S-20;
// registered here since S-19 (c)): the torrent streaming tables, whose owner stays
// "parked/torrentstream" (torrentstream_settings, torrentstream_histories), then the transcoding
// settings and the OCR tracks (owner "playback", mediastream_settings, ocr_tracks). The owners' names and their versions never
// change.
func SeanimeDBTables() []sqlitex.OwnedModels {
	return []sqlitex.OwnedModels{
		{Owner: "parked/torrentstream", Models: []any{&models.TorrentstreamSettings{}, &playbacksqlite.TorrentstreamHistory{}}},
		{Owner: "playback", Models: []any{&models.MediastreamSettings{}, &playbacksqlite.OcrTrack{}}, Later: []sqlitex.Migration{
			// #100: the video conversion settings (nullable columns: an existing row keeps the
			// defaults).
			{Version: 2, Name: "video conversion settings (#100)", Apply: sqlitex.AutoMigrate(&models.MediastreamSettings{})},
			// #100: the OCR tracks of image subtitles (a new table).
			{Version: 3, Name: "OCR tracks (#100)", Apply: sqlitex.AutoMigrate(&playbacksqlite.OcrTrack{})},
			// #100: an OCR track's failures in a row and when it may run again (failures,
			// retry_after), for files that ran version 3 before those columns existed.
			{Version: 4, Name: "OCR track retries (#100)", Apply: sqlitex.AutoMigrate(&playbacksqlite.OcrTrack{})},
		}},
	}
}

// NewSeanimeDBStore builds the playback module's table code on seanime.db, caching the
// transcoding settings in mediastreamSettings (nil: a new one). internal/host gives it to the
// legacy app database (internal/database/db).
func NewSeanimeDBStore(handle *sqlitex.DB, logger *zerolog.Logger, mediastreamSettings *sharedsettings.Store[models.MediastreamSettings]) *playbacksqlite.Store {
	return playbacksqlite.NewStore(handle.Gorm(), logger, mediastreamSettings)
}
