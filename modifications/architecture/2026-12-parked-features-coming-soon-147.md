# Parked features show "Coming soon" in the web (#147)

Date: 2026-12
Files: `seanime-web/src/app/(main)/_features/parked/coming-soon.tsx`, `seanime-web/src/app/(main)/settings/page.tsx`, `seanime-web/src/app/(main)/settings/_containers/logs-settings.tsx`, `seanime-web/src/app/(main)/_features/sea-command/sea-command-actions.tsx`, `seanime-web/src/app/(main)/_features/home/home-toolbar.tsx`, `seanime-web/src/app/(main)/manga/_lib/handle-discord-manga-presence.ts`, `internal/host/moduleset.go`, `internal/parked/*/module.go`, `docs/architecture/overview.md`, `docs/images/parked-*.png`

## 2026-12 (refactor step S-16a, #147)

The web's controls for features parked on the server stay visible but disabled, with a "Coming
soon" tooltip, instead of failing with an error when used (decided by the owner).

- **`ComingSoon`** (Garceslab Anime code, `_features/parked/coming-soon.tsx`): wraps a disabled
  control so it shows "Coming soon" on hover (a disabled button gets no pointer events, so the
  tooltip sits on a wrapper).
- **Seanime web code using it:** the Discord tab of the settings (Discord rich presence, #127);
  the "Record an issue" buttons of the settings page and of Logs, and the `/issue` command of the
  command palette, which now shows "Coming soon" and can't be selected (issue recorder, #128); the
  Library Explorer button of the home toolbar (#129).
- **Manga reader** (`handle-discord-manga-presence.ts`): no longer calls the parked Discord
  routes when Discord was enabled in saved settings.
- **Server** (`internal/host/moduleset.go`, Garceslab Anime code): the skeletons of parked
  features have a `Parked` method, and host logs `host: Module parked` for them instead of
  `host: Module started`; test `TestParkedModulesAreLoggedAsParked`.
- Screenshots in `docs/images/parked-*.png`, shown in `../../docs/architecture/overview.md`.
