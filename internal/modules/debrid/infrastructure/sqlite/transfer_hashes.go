// Package sqlite keeps the debrid module's tables of seanime.db that only the module uses
// (refactor step S-13): today debrid_transfer_hashes. The other debrid tables
// (debrid_settings, dummy_debrid_settings, debrid_torrent_items) are still read and written by
// legacy code through internal/database (see the module's README.md).
package sqlite

import (
	"errors"

	"gorm.io/gorm"
)

// TransferHashes reads and writes debrid_transfer_hashes (was internal/database/db's
// GetDebridTransferHashes, UpsertDebridTransferHash and DeleteDebridTransferHash).
type TransferHashes struct {
	gormdb *gorm.DB
}

// NewTransferHashes uses the table in gormdb (seanime.db). The table is created by the app
// database's migration, which gets Models from internal/host.
func NewTransferHashes(gormdb *gorm.DB) *TransferHashes {
	return &TransferHashes{gormdb: gormdb}
}

func (t *TransferHashes) GetDebridTransferHashes(provider string) ([]*DebridTransferHash, error) {
	var res []*DebridTransferHash
	err := t.gormdb.Where("provider = ?", provider).Find(&res).Error
	if err != nil {
		return nil, err
	}

	return res, nil
}

func (t *TransferHashes) UpsertDebridTransferHash(provider, transferId, hash string) error {
	var existing DebridTransferHash
	err := t.gormdb.Where("provider = ? AND transfer_id = ?", provider, transferId).First(&existing).Error
	if err == nil {
		existing.Hash = hash
		return t.gormdb.Save(&existing).Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	return t.gormdb.Create(&DebridTransferHash{
		Provider:   provider,
		TransferID: transferId,
		Hash:       hash,
	}).Error
}

func (t *TransferHashes) DeleteDebridTransferHash(provider, transferId string) error {
	return t.gormdb.Where("provider = ? AND transfer_id = ?", provider, transferId).Delete(&DebridTransferHash{}).Error
}
