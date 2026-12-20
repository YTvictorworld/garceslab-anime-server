package seanimedb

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
//
// Since refactor step S-19 (c) each module registers its owner's models and later versions
// (its SeanimeDBTables), and this package lists the owners in the order the server always
// migrated them. The owner names and version numbers in schema_versions never change.

// ownerTables are seanime.db's owners and their models that every server and the mobile server
// migrate, in the order the server migrated them before S-20 (they were the models of
// internal/database/models).
func ownerTables() []sqlitex.OwnedModels {
	return []sqlitex.OwnedModels{
		{Owner: "library", Models: []any{&models.LocalFiles{}, &models.SilencedMediaEntry{}, &models.PlaylistEntry{} /* legacy playlists */, &models.Playlist{}}},
		{Owner: "settings", Models: []any{&models.Settings{}, &models.Theme{}}, Later: []sqlitex.Migration{
			// #337 dropped gorm's default:true from rich_presence_use_media_title_status. On a
			// file whose settings version 1 ran before that (version 1 runs only once), the column
			// still has DEFAULT true; GORM's AutoMigrate of the settings model rebuilds the table
			// without it, keeping every row and value: the same rebuild the server does on a file
			// that never ran versioned migrations. Where the DEFAULT is already gone it does nothing.
			{Version: 2, Name: "settings without the DEFAULT of rich_presence_use_media_title_status (#337)", Apply: sqlitex.AutoMigrate(&models.Settings{})},
		}},
		{Owner: "catalog", Models: []any{&models.Account{}, &models.Mal{}, &models.MediaFiller{}, &models.CustomSourceCollection{}, &models.CustomSourceIdentifier{}, &models.MediaMetadataParent{}}},
		{Owner: "releases", Models: []any{&models.AutoSelectProfile{}}},
		{Owner: "parked/torrentstream", Models: []any{&models.TorrentstreamSettings{}, &models.TorrentstreamHistory{}}},
		{Owner: "playback", Models: []any{&models.MediastreamSettings{}}},
		{Owner: "debrid", Models: []any{&models.DebridSettings{}, &models.DummyDebridSettings{}, &models.DebridTorrentItem{}}},
		{Owner: "extensions", Models: []any{&models.PluginData{}}},
		//&models.MangaChapterContainer{}, (never migrated)
	}
}

// Schemas returns seanime.db's versioned migrations: the owners' tables (ownerTables) and extra
// (the debrid module's own table and the parked features' tables, which the normal server passes
// and the mobile server doesn't), grouped by owner. An extra owner that also has tables in
// ownerTables is merged into the same schema, its models first; the other extra owners come
// first, as the extra models were migrated first before S-20.
func Schemas(extra ...sqlitex.OwnedModels) []sqlitex.ModuleSchema {
	owners := ownerTables()
	byOwner := map[string]int{}
	for i, o := range owners {
		byOwner[o.Owner] = i
	}
	var out []sqlitex.OwnedModels
	for _, e := range extra {
		if i, ok := byOwner[e.Owner]; ok {
			owners[i].Models = append(append([]any{}, e.Models...), owners[i].Models...)
			continue
		}
		out = append(out, e)
	}
	out = append(out, owners...)

	schemas := make([]sqlitex.ModuleSchema, 0, len(out))
	for _, o := range out {
		migrations := []sqlitex.Migration{
			{Version: 1, Name: "snapshot of the schema (GORM models)", Apply: sqlitex.AutoMigrate(o.Models...)},
		}
		schemas = append(schemas, sqlitex.ModuleSchema{
			Module:     o.Owner,
			Migrations: append(migrations, o.Later...),
		})
	}
	return schemas
}

// AllModels are every model of seanime.db, for the additive AutoMigrate of every start: the extra
// models first, then the owners' (ownerTables). It only adds what is missing; every owner's
// version 1 has already created that owner's tables from the same models, so on any file it
// only creates an extra table that was left out when its owner's version 1 was recorded (the
// mobile server doesn't pass the extra models), or a column or index a model gained since.
func AllModels(extra ...sqlitex.OwnedModels) []any {
	var all []any
	for _, e := range extra {
		all = append(all, e.Models...)
	}
	for _, o := range ownerTables() {
		all = append(all, o.Models...)
	}
	return all
}

// migrateTables runs seanime.db's versioned migrations, then GORM's AutoMigrate of every model,
// exactly as every start did before S-20. The versioned migrations record what has been done and
// carry the changes AutoMigrate can't make or that must happen once (renames, data changes,
// dropping a column DEFAULT like settings version 2); the AutoMigrate of every start keeps adding
// what a model gains (a new field, a new model) on every existing file, so a model change can
// never leave an install without a column a new install has.
func migrateTables(db *gorm.DB, extra []sqlitex.OwnedModels) error {
	if err := sqlitex.Migrate(context.Background(), db, Schemas(extra...)...); err != nil {
		return err
	}
	return db.AutoMigrate(AllModels(extra...)...)
}
