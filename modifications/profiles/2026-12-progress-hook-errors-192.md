# A plugin can stop an episode progress update with an error from its hook (#192)

Date: 2026-12
Files: `internal/catalog/anilist_platform/shared.go`, `internal/catalog/anilist_platform/shared_characterization_test.go`, `internal/catalog/anilist_platform/anilist_platform_characterization_test.go`, `docs/development/testing.md`

## 2026-12 (progress update hook errors, #192)

- **Platform helper** (`TriggerUpdateEntryProgressHooks` in
  `internal/catalog/anilist_platform/shared.go`, used by the AniList platform and the profiles'
  local platform): Seanime ignored the errors of the "before progress update" and "after progress
  update" hooks, so a plugin couldn't stop a progress update by returning an error (the progress
  was still sent), while the other list changes (edit entry, repeat, delete) do stop. Both errors
  are now returned like those: a "before" hook error stops the update and is returned; an "after"
  hook error is returned after the update was sent (as for the other "after" hooks).
- **Tests:** `TestCharPlatformHelperHooks` and `TestCharUpdateEntryProgress` (they locked the
  ignored errors). See `../../docs/development/testing.md`.
