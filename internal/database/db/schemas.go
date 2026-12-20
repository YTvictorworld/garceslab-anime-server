package db

import (
	"context"
	"seanime/internal/database/models"
	"seanime/internal/shared/sqlitex"

	"gorm.io/gorm"
)

// seanime.db's schema is versioned per owner module (refactor step S-20): each owner of tables in
// internal/archtest/table_owners.txt has its list of migrations, recorded in schema_versions.
// Version 1 of each is GORM's AutoMigrate of the owner's models, the same call the server made
// on every start before: on a new file it creates the tables; on a file from any earlier build it
// adds what is missing and changes nothing else, then it is recorded and doesn't run again. A
// later change to a table is a new version of its owner, never a change to version 1.

// OwnedModels are the GORM models of one owner's tables in seanime.db.
type OwnedModels struct {
	// Owner is the module or parked feature that owns the tables (table_owners.txt).
	Owner  string
	Models []any
}

// legacyModels are the models whose package is still internal/database/models, by owner, in
// the order the server migrated them before S-20. They move to their owners' infrastructure
// with refactor step S-19, with their migrations.
func legacyModels() []OwnedModels {
	return []OwnedModels{
		{Owner: "library", Models: []any{&models.LocalFiles{}, &models.SilencedMediaEntry{}, &models.PlaylistEntry{} /* legacy playlists */, &models.Playlist{}}},
		{Owner: "settings", Models: []any{&models.Settings{}, &models.Theme{}}},
		{Owner: "catalog", Models: []any{&models.Account{}, &models.Mal{}, &models.MediaFiller{}, &models.CustomSourceCollection{}, &models.CustomSourceIdentifier{}, &models.MediaMetadataParent{}}},
		{Owner: "releases", Models: []any{&models.AutoSelectProfile{}}},
		{Owner: "parked/torrentstream", Models: []any{&models.TorrentstreamSettings{}, &models.TorrentstreamHistory{}}},
		{Owner: "playback", Models: []any{&models.MediastreamSettings{}}},
		{Owner: "debrid", Models: []any{&models.DebridSettings{}, &models.DummyDebridSettings{}, &models.DebridTorrentItem{}}},
		{Owner: "extensions", Models: []any{&models.PluginData{}}},
		//&models.MangaChapterContainer{}, (never migrated)
	}
}

// Schemas returns seanime.db's versioned migrations: the models of this package and extra (the
// models of the modules' own tables and of the parked features), grouped by owner. An extra owner
// that also has models here is merged into the same schema; the other extra owners come first,
// as the extra models were migrated first before S-20.
func Schemas(extra ...OwnedModels) []sqlitex.ModuleSchema {
	legacy := legacyModels()
	byOwner := map[string]int{}
	for i, o := range legacy {
		byOwner[o.Owner] = i
	}
	var out []OwnedModels
	for _, e := range extra {
		if i, ok := byOwner[e.Owner]; ok {
			legacy[i].Models = append(append([]any{}, e.Models...), legacy[i].Models...)
			continue
		}
		out = append(out, e)
	}
	out = append(out, legacy...)

	later := laterMigrations()
	schemas := make([]sqlitex.ModuleSchema, 0, len(out))
	for _, o := range out {
		migrations := []sqlitex.Migration{
			{Version: 1, Name: "snapshot of the schema (GORM models)", Apply: sqlitex.AutoMigrate(o.Models...)},
		}
		schemas = append(schemas, sqlitex.ModuleSchema{
			Module:     o.Owner,
			Migrations: append(migrations, later[o.Owner]...),
		})
	}
	return schemas
}

// laterMigrations are the versions after 1, by owner. Never change a released one: add the next.
func laterMigrations() map[string][]sqlitex.Migration {
	return map[string][]sqlitex.Migration{
		"settings": {
			// #337 dropped gorm's default:true from rich_presence_use_media_title_status. On a
			// file whose settings version 1 ran before that (version 1 runs only once), the column
			// still has DEFAULT true; GORM's AutoMigrate of the settings model rebuilds the table
			// without it, keeping every row and value: the same rebuild the server does on a file
			// that never ran versioned migrations. Where the DEFAULT is already gone it does nothing.
			{Version: 2, Name: "settings without the DEFAULT of rich_presence_use_media_title_status (#337)", Apply: sqlitex.AutoMigrate(&models.Settings{})},
		},
	}
}

func migrateTables(db *gorm.DB, schemas []sqlitex.ModuleSchema) error {
	if schemas == nil {
		schemas = Schemas()
	}
	return sqlitex.Migrate(context.Background(), db, schemas...)
}
