# Settings module

The routes of the app settings and the theme (refactor step S-19 (b) moved them here from
`internal/handlers`; their paths, answers and file names didn't change):

- `webapi/settings.go`: `GET`/`PATCH /settings`, `PATCH /settings/path` (one field),
  `POST /start` (the first setup), `PATCH /settings/media-player` and
  `PATCH /settings/auto-downloader` (the parked auto-downloader's settings are still saved);
- `webapi/getting_started_player_settings.go`: the first setup's torrent streaming and
  transcoding choices, saved in the background;
- `webapi/theme.go`: `GET`/`PATCH /theme`.

What the routes need from outside comes in `webapi.Deps`: the legacy app (`App`, an adapter over
`core.App`, which still owns the settings tables and refreshes its parts after a save), the
security module's settings guards (strict mode, the settings that run programs), the profiles
module's hooks (a profile's own settings fields and theme) and the system module's server status,
which a save answers with.

The settings themselves (the tables, the cached values in `internal/shared/settings`) don't move
in this step: the database models wait for the versioned migrations (S-20).
