# Each browser tab of the web app is its own device (#397)

Date: 2026-12
Files: `internal/modules/security/webapi/client_tab_identity.go`, `internal/core/app.go`, `internal/shared/secretfile/secretfile.go`, `internal/modules/profiles/infrastructure/sqlite/device_cleanup.go`, `internal/modules/profiles/infrastructure/sqlite/service.go`, `internal/modules/profiles/infrastructure/profilews/profilews.go`, `internal/modules/profiles/module.go`, `internal/modules/security/webapi/middleware.go`, `internal/modules/security/webapi/guards.go`, `seanime-web/src/lib/server/client-id.ts`, `seanime-web/src/api/client/requests.ts`, `seanime-web/src/api/hooks/subtranslate.hooks.ts`, `seanime-web/src/app/websocket-provider.tsx`, `seanime-web/src/app/(main)/_features/native-player/session-ended.ts`, `seanime-web/src/app/(main)/medialinks/page.tsx`, `seanime-web/src/api/hooks/status.hooks.ts`, `docs/features/web-tabs-as-devices.md`

## 2026-12 (a client id per tab, #397)

- **A client id per browser tab** (`internal/modules/security/webapi/client_tab_identity.go`,
  `middleware.go`; `seanime-web/src/lib/server/client-id.ts`): Seanime's web app kept one client id
  for the whole browser (the cookie and `localStorage`), so with two tabs open a player event
  reached both and starting an episode in one tab played it in both. A web tab now sends
  `X-Seanime-Client-Tab: 1` (`?tab=1` on `/events`) and gets a client id of its own made and signed
  by the server (`<browser id>~<random>`), kept in the tab's `sessionStorage`; a duplicated tab is
  told apart with a Web Lock per id and gets a new one; the secret that signs the proofs is now kept in the data directory (`client-identity.secret`, 0600, `internal/core/app.go` with `internal/shared/secretfile`; Seanime made a new one on every start), so a tab keeps its id after a restart only with its real proof; a tab never takes an unsigned claim (the old claim of trusted local apps stays for requests without the tab header, #403). The secret file must be a regular file and is kept at 0600. The Web Lock is named after a random token, not the id. Only browser builds ask for it (not the desktop or mobile builds); every answer to a tab renews the cookie's expiry. The cookie keeps the browser
  id. The tab's requests and websocket wait for its id (`requests.ts`, `websocket-provider.tsx`).
  Clients without the header (TV, mobile, desktop) are unchanged.
- **Playback links don't go by the cookie** (`middleware.go`): a playback session's playlists and
  segments are opened by their token; the cookie (the browser's) no longer names their device.
- **"Another device or browser tab"** (`session-ended.ts`): the message when the same profile starts
  playing elsewhere.
- **The local subtitle list and the diagnostic downloads send the tab's headers** (`medialinks/page.tsx`, `status.hooks.ts`): the profile cookie
  belongs to a tab's client id, so that request names the tab and its profile like the API calls.
- **Device records are cleaned up** (`internal/modules/profiles/infrastructure/sqlite/device_cleanup.go`,
  `profilews/profilews.go`): with a client id per tab, the `profile_devices` rows, the in-memory
  touch times and the websocket tags grew with every tab and never shrank. Rows not seen for 30
  days are purged by the purge loop, touch times are swept once they no longer throttle, tags of
  clients not connected and not seen for a day are pruned; logout now really drops a device's touch
  times. No migration. Tests in `device_cleanup_test.go` and `tags_prune_test.go`.
- See `../../docs/features/web-tabs-as-devices.md`; tests in `client_tab_identity_test.go`,
  `playback_links_test.go`, `internal/host/tab_identity_test.go` and `client-id.test.ts`.
