package sqlite

import "seanime/internal/database/models"

// Models are the GORM models of the module's tables. internal/host passes them to the app
// database, which migrates them with its own (they were in internal/database/models).
func Models() []any {
	return []any{&DebridTransferHash{}}
}

// DebridTransferHash persists the info hash a debrid provider transfer was created from.
// Some providers (e.g. Premiumize) never expose a transfer's info hash via their own API,
// so this is the only way to recover the hash <-> transfer id mapping across restarts.
type DebridTransferHash struct {
	models.BaseModel
	Provider   string `gorm:"column:provider;uniqueIndex:idx_debrid_transfer_hash" json:"provider"`
	TransferID string `gorm:"column:transfer_id;uniqueIndex:idx_debrid_transfer_hash" json:"transferId"`
	Hash       string `gorm:"column:hash;index" json:"hash"`
}
