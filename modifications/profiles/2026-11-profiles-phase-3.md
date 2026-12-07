# Profiles phase 3: favourites, entry editor, custom lists, private AniList import

Date: 2026-11
Files: `internal/profiles/localplatform/{favourites,editor,customlists}.go`, `internal/handlers/profiles_library.go`, `docs/features/profiles-phase3.md`, `internal/profiles/importer/anilist_account.go`

## 2026-11 (profiles, phase 3: AniList-like features)

- **Favourites, full entry editor, custom list management, recently watched**
  (`internal/profiles/localplatform/{favourites,editor,customlists}.go`,
  `internal/handlers/profiles_library.go`), stored per profile on the existing tables. The web
  adds a favourite button, notes/private/custom lists in the entry editor and "Manage lists";
  stats are computed locally. See `docs/features/profiles-phase3.md`.
- **Private AniList import with a one-time token** and favourites import
  (`internal/profiles/importer/anilist_account.go`); the token is never stored.
