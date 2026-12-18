package sqlite

import profiles "seanime/internal/modules/profiles/contracts"

// profileRow is a row of the profiles table. The contract's Profile has no storage tags; the
// service reads and writes this type and maps it (refactor step S-12, archtest gorm-types).
type profileRow struct {
	ID             int64   `gorm:"column:id;primaryKey"`
	Name           string  `gorm:"column:name"`
	AvatarID       string  `gorm:"column:avatar_id"`
	Color          *string `gorm:"column:color"`
	PinHash        *string `gorm:"column:pin_hash"`
	PinFailed      int     `gorm:"column:pin_failed"`
	PinLockedUntil *int64  `gorm:"column:pin_locked_until"`
	TokenVersion   int64   `gorm:"column:token_version"`
	SortOrder      int     `gorm:"column:sort_order"`
	ScoreFormat    string  `gorm:"column:score_format"`
	TitleLanguage  string  `gorm:"column:title_language"`
	DeletedAt      *int64  `gorm:"column:deleted_at"`
	CreatedAt      int64   `gorm:"column:created_at"`
	UpdatedAt      int64   `gorm:"column:updated_at"`
	LastUsedAt     *int64  `gorm:"column:last_used_at"`
}

func (profileRow) TableName() string { return "profiles" }

func (r *profileRow) toProfile() *profiles.Profile {
	return &profiles.Profile{
		ID: r.ID, Name: r.Name, AvatarID: r.AvatarID, Color: r.Color, PinHash: r.PinHash,
		PinFailed: r.PinFailed, PinLockedUntil: r.PinLockedUntil, TokenVersion: r.TokenVersion,
		SortOrder: r.SortOrder, ScoreFormat: r.ScoreFormat, TitleLanguage: r.TitleLanguage,
		DeletedAt: r.DeletedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, LastUsedAt: r.LastUsedAt,
	}
}

func profileRowOf(p *profiles.Profile) *profileRow {
	return &profileRow{
		ID: p.ID, Name: p.Name, AvatarID: p.AvatarID, Color: p.Color, PinHash: p.PinHash,
		PinFailed: p.PinFailed, PinLockedUntil: p.PinLockedUntil, TokenVersion: p.TokenVersion,
		SortOrder: p.SortOrder, ScoreFormat: p.ScoreFormat, TitleLanguage: p.TitleLanguage,
		DeletedAt: p.DeletedAt, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, LastUsedAt: p.LastUsedAt,
	}
}

// auditRow is a row of profile_audit.
type auditRow struct {
	ID              int64   `gorm:"column:id;primaryKey"`
	ActorProfileID  *int64  `gorm:"column:actor_profile_id"`
	TargetProfileID int64   `gorm:"column:target_profile_id"`
	TargetName      string  `gorm:"column:target_name"`
	Action          string  `gorm:"column:action"`
	Detail          *string `gorm:"column:detail"`
	CreatedAt       int64   `gorm:"column:created_at"`
}

func (auditRow) TableName() string { return "profile_audit" }

func (r *auditRow) toEntry() *profiles.ProfileAuditEntry {
	return &profiles.ProfileAuditEntry{
		ID: r.ID, ActorProfileID: r.ActorProfileID, TargetProfileID: r.TargetProfileID,
		TargetName: r.TargetName, Action: r.Action, Detail: r.Detail, CreatedAt: r.CreatedAt,
	}
}
