package sqlite

import "seanime/internal/database/models"

// The custom source collections (custom_source_collections): one row per extension and type
// ("anime" or "manga"). The queries were internal/catalog/customsource's until refactor step
// S-19 (c), unchanged.

// GetCustomSourceCollection returns the collection of extId of the type, and whether it exists.
func (db *Store) GetCustomSourceCollection(extId string, collectionType string) (*models.CustomSourceCollection, bool) {
	var lc models.CustomSourceCollection
	err := db.gormdb.Where("type = ? AND extension_id = ?", collectionType, extId).First(&lc).Error
	return &lc, err == nil
}

// GetCustomSourceCollections returns every collection of the type, and whether they could be read.
func (db *Store) GetCustomSourceCollections(collectionType string) ([]*models.CustomSourceCollection, bool) {
	var lc []*models.CustomSourceCollection
	err := db.gormdb.Where("type = ?", collectionType).Find(&lc).Error
	return lc, err == nil
}

// SaveCustomSourceCollection saves value as the collection of extId of the type: it updates the
// row if there is one, or adds it.
func (db *Store) SaveCustomSourceCollection(extId string, collectionType string, value []byte) error {
	// Check if collection already exists
	lc, ok := db.GetCustomSourceCollection(extId, collectionType)
	if ok {
		lc.Value = value
		return db.gormdb.Save(&lc).Error
	}

	lcN := models.CustomSourceCollection{
		ExtensionId: extId,
		Type:        collectionType,
		Value:       value,
	}

	return db.gormdb.Save(&lcN).Error
}

// DeleteAllCustomSourceCollections deletes every custom source collection (the version migration
// of 3.0.0–3.0.3, internal/core/migrations.go).
func (db *Store) DeleteAllCustomSourceCollections() error {
	return db.gormdb.Where("1 = 1").Delete(&models.CustomSourceCollection{}).Error
}
