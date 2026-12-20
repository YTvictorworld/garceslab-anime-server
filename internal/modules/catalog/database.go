package catalog

import (
	"seanime/internal/database/models"
	catalogcontracts "seanime/internal/modules/catalog/contracts"
	catalogsqlite "seanime/internal/modules/catalog/infrastructure/sqlite"
	"seanime/internal/shared/sqlitex"

	"github.com/rs/zerolog"
)

// SeanimeDBTables are the catalog's tables in seanime.db (accounts, mals, media_fillers,
// custom_source_collections, custom_source_identifiers, media_metadata_parents), in the order the
// server always migrated them, with the owner's versioned migrations (refactor step S-20;
// registered here since S-19 (c)). The owner's name and its versions never change.
func SeanimeDBTables() sqlitex.OwnedModels {
	return sqlitex.OwnedModels{Owner: "catalog", Models: []any{
		&models.Account{}, &models.Mal{}, &catalogsqlite.MediaFiller{}, &models.CustomSourceCollection{},
		&catalogsqlite.CustomSourceIdentifier{}, &models.MediaMetadataParent{},
	}}
}

// NewSeanimeDBStore builds the catalog's table code on seanime.db. internal/host gives it to the
// legacy app database (internal/database/db).
func NewSeanimeDBStore(handle *sqlitex.DB, logger *zerolog.Logger) *catalogsqlite.Store {
	return catalogsqlite.NewStore(handle.Gorm(), logger)
}

// NewMediaSnapshots builds the code of the catalog's metadata snapshots (media_snapshots) on
// profiles.db, for the shared metadata service of the profiles (internal/profiles/metadata).
func NewMediaSnapshots(profilesDB *sqlitex.DB) catalogcontracts.MediaSnapshots {
	return catalogsqlite.NewSnapshots(profilesDB.Gorm())
}

// ProfilesDBLegacyTables are the statements that create this module's tables in profiles.db in
// the old list of the file, which the profiles module's version 1 runs on a file made before
// refactor step S-20; internal/host passes them to it.
func ProfilesDBLegacyTables() []string { return catalogsqlite.LegacyProfilesDBTables() }
