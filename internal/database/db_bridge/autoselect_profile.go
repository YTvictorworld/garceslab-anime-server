package db_bridge

import (
	"context"
	"seanime/internal/database/db"
	"seanime/internal/modules/catalog/contracts/anime"

)

func FindAutoSelectProfile(db *db.Database) (*anime.AutoSelectProfile, bool) {
	profile, err := GetAutoSelectProfile(db)
	return profile, err == nil && profile.DbID != 0
}

// ProfileAutoSelectHook (profiles-hook) returns the auto-select profile of the
// local profile that owns the playback, if it has one.
var ProfileAutoSelectHook func() (*anime.AutoSelectProfile, bool)

// ProfileAutoSelectCtxHook (profiles-hook, phase 2) returns the auto-select
// profile of the local profile in ctx (the request's profile; nil if it has
// none) and whether ctx carries a profile at all.
var ProfileAutoSelectCtxHook func(ctx context.Context) (p *anime.AutoSelectProfile, hasProfile bool)

// FindAutoSelectProfileCtx is FindAutoSelectProfile for the profile in ctx: with
// several playbacks at once, a stream start uses the profile that asked for it
// instead of the playback lane owner's (profiles-hook, phase 2).
func FindAutoSelectProfileCtx(ctx context.Context, db *db.Database) (*anime.AutoSelectProfile, bool) {
	if ProfileAutoSelectCtxHook != nil && ctx != nil {
		if p, hasProfile := ProfileAutoSelectCtxHook(ctx); hasProfile {
			if p != nil {
				return p, true
			}
			// The profile has none of its own: the server's, never another profile's.
			g, err := GetGlobalAutoSelectProfile(db)
			return g, err == nil && g.DbID != 0
		}
	}
	return FindAutoSelectProfile(db)
}

// GetAutoSelectProfile returns the single autoselect profile if it exists
func GetAutoSelectProfile(db *db.Database) (*anime.AutoSelectProfile, error) {
	if ProfileAutoSelectHook != nil { // profiles-hook
		if p, ok := ProfileAutoSelectHook(); ok {
			return p, nil
		}
	}
	return GetGlobalAutoSelectProfile(db)
}

// GetGlobalAutoSelectProfile returns the global (server) autoselect profile (profiles-hook).
func GetGlobalAutoSelectProfile(db *db.Database) (*anime.AutoSelectProfile, error) {
	return db.GetGlobalAutoSelectProfile()
}

// SaveAutoSelectProfile saves or updates the autoselect profile
// Since there's only one profile at all time, this will create or update it
func SaveAutoSelectProfile(db *db.Database, profile *anime.AutoSelectProfile) error {
	return db.SaveAutoSelectProfile(profile)
}

// DeleteAutoSelectProfile deletes the autoselect profile
func DeleteAutoSelectProfile(db *db.Database) error {
	return db.DeleteAutoSelectProfile()
}
