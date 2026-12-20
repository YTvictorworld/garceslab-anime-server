package sqlite

import (
	"gorm.io/gorm/clause"
)

func (db *Store) UpsertToken(token *Token) (*Token, error) {

	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(token).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("Failed to save token in the database")
		return nil, err
	}
	return token, nil

}
