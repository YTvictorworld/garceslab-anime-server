# Turning off the Discord "media title as status" option sticks (#337)

Date: 2026-12
Files: `internal/database/models/models.go`, `internal/database/db/settings.go`

## 2026-12 (Discord settings, #337)

- **Turning off "use the media title as the status" now sticks** (Seanime code,
  `internal/database`): `DiscordSettings.RichPresenceUseMediaTitleStatus` had the gorm tag
  `default:true`. On a save (`UpsertSettings`, an insert with "on conflict update all") gorm
  replaces a zero value of a field with a default by that default, so a saved false became true
  in the returned value, the cache and the database row. The tag is gone; the option still
  starts on, because the first save of a new installation (no settings row yet) turns it on, as
  the gorm default did (with `models.NewDiscordSettings()` when it has no Discord settings).
  Later saves keep what they are given. With the tag
  gone, `keepSavedColumnDefaults` (#331, which copied the gorm-filled default back into the
  returned value and the cache) is not needed and was removed: the cache holds what the database
  holds. No hand-written migration: every save writes the column, so a DEFAULT left on it in a
  database from before would never apply; gorm's automatic table update drops it on the next
  start anyway, keeping the stored value. Regression tests in
  `internal/database/db/settings_discord_default_337_test.go`:
  `TestDiscordMediaTitleStatusTurnedOffSticks` (save true, save false, reopen: false),
  `TestDiscordMediaTitleStatusStartsOnForNewSettings`,
  `TestSettingsSaveAlwaysWritesTheDiscordMediaTitleStatusColumn` and
  `TestDiscordMediaTitleStatusInADatabaseFromBefore337`.
