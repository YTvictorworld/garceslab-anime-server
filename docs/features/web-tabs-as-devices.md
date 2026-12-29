# Each browser tab is its own device
<!-- summary: Why two tabs of the web app don't play each other's episodes, how a tab gets its own signed client id, and what it changes for viewers, profiles and security. -->

With two tabs of the web app open, starting an episode in one tab used to open the player and
play it in **both** tabs (#397). Now each tab is a device of its own: the player opens only in the
tab where you pressed play, and two tabs count as two viewers.

## Why it happened

The server knows a device by its **client id**. It sends the player's events to one client id
(open the player and wait for the stream, the stream's state, the translated subtitles, "the
start was cancelled") and counts each client id once in the viewer slots, the "Now watching" list
and the per-device playback. The web app kept its client id in a cookie and in `localStorage`, both
shared by every tab of the browser, so all the tabs had the same client id and all of them took
every player event.

## How a tab gets its own id

| | |
|---|---|
| New tab | It has no id yet. Its first request asks the server for one: `GET /api/v1/status` with the header `X-Seanime-Client-Tab: 1` and no client id. The server answers a new id and its signed proof in the `X-Seanime-Client-Id` and `X-Seanime-Client-Id-Proof` headers. The tab's other requests and its websocket wait for that answer, so a tab never ends up with two ids. |
| Every request | The tab sends `X-Seanime-Client-Tab: 1` with its id and proof; the websocket sends `?tab=1&id=…&proof=…` on `/events`. Every answer carries a renewed proof. |
| Reload | The id and proof are in the tab's `sessionStorage`, so the tab keeps its id (and its profile, without the PIN). |
| Duplicated tab | "Duplicate tab" (and, in some browsers, a link opened in a new tab) copies `sessionStorage`, id included. Each open tab holds a [Web Lock](https://developer.mozilla.org/docs/Web/API/Web_Locks_API) named after its id; a tab that can't take the lock of the id it found (the original tab still holds it, after waiting up to a second in case it was just a reload) forgets that id and asks for a new one. In a browser without Web Locks a duplicated tab keeps the original's id, as all tabs did before. |
| Server restart | The proofs' secret is new on every server start, so the old proofs stop being valid. A tab keeps its id anyway when the id belongs to the browser that sends it (see below); it gets a new proof with the next answer. |

The id is made by the server, never by the tab: `<browser id>~<32 random hex characters>`, where
the browser id is the client id cookie (`Seanime-Client-Id`, HttpOnly). The cookie keeps the
browser id; a tab's requests never overwrite it with the tab's id.

Code: `internal/modules/security/webapi/client_tab_identity.go` (the server's rules, used by the
client identity middleware in `middleware.go`) and `seanime-web/src/lib/server/client-id.ts` (the
tab's side); the requests wait for the id in `seanime-web/src/api/client/requests.ts`
(`ensureClientIdentity`), the websocket in `seanime-web/src/app/websocket-provider.tsx`.

## Security

A tab's id can't be made up or taken from another device:

- The server accepts a tab's id when its proof is valid (the same signed proof as every client), or
  when a trusted app claims it (the rule the desktop app already had), or, without a valid proof,
  only when the id starts with the browser id the request's own cookie holds and ends with a
  well-formed random part. Holding a browser's HttpOnly cookie is already what makes a request that
  browser's device, so this lets nobody be a device they couldn't be before. A cookie that holds a
  tab id is not a browser id.
- Otherwise the request gets a new id of its own browser.

A playback session's playlists and segments (`/api/v1/playback/hls/…`, see
[browser playback](browser-playback.md#security-details)) no longer go by the cookie: the cookie is
the browser's while the session is a tab's. Their token opens them, as it always did for a request
without the cookie, so ignoring the cookie lets nothing new in; a request that names its device
with the header must still be the session's device.

## What it changes

- **Player events** reach only the tab they are for. The test
  `internal/host/tab_identity_test.go` connects two tabs of one browser through the real
  middleware and `/events` and checks that a player event for tab A doesn't reach tab B.
- **Viewer slots.** Two tabs playing at once take two of the three viewer slots, like two devices.
  On the **same profile**, starting an episode in a second tab ends the first tab's playback, as it
  does on a second device of the profile (one profile watches one thing at a time); the first tab
  says "This profile started playing on another device or browser tab." Tabs that only browse
  take no slot.
- **Profiles.** A profile is still chosen per tab (#390). A profile session is bound to its client
  id, so a duplicated tab, which gets a new id, asks "Who's watching?" again and the PIN, if the
  profile has one. A reload keeps the profile, as before.
- **Continue watching and resume positions** belong to the profile, not the device: two tabs on one
  profile update the same list, as two devices do.
- **Requests that can't send headers** (a video element, subtitle and font files, image links) go by
  the browser's cookie, as before; the server routes they use don't depend on the tab and need no
  profile. The profile cookie belongs to the tab that picked the profile (its client id), not to the
  browser's cookie, so a request that needs the profile sends the tab's headers: the local subtitle
  list of the external player links page now does (`medialinks/page.tsx`).
- **The TV app, the mobile and desktop apps** don't send `X-Seanime-Client-Tab`, so their identity
  works exactly as before.

## Device records don't grow forever

A client id per tab means a new one for every tab opened (before, one per browser, renewed after a
day without use). Three records per client id were kept and never shrank; now each is cleaned up:

| Record | Kept | Cleanup |
|---|---|---|
| `profile_devices` row (the profile a device used last, for event routing) | Until the device is not seen for **30 days** (`DeviceRetention`) | The profiles purge loop (at start, then every 6 hours) deletes older rows. A device in use touches its row at least once a minute of requests, and a profile session lasts at most 24 hours, so such a row belongs to no session. Never less than 24 hours, whatever is asked. |
| In-memory time of the last row write (only throttles those writes to one a minute) | While it still throttles | Entries older than a minute are swept while touching, at most once a minute: the map holds the devices active in the last minute or two. Logout now really removes the device's entries (it removed nothing: the keys hold the profile too). |
| In-memory websocket tag (the profile whose broadcasts a client gets) | While the client is connected, or was tagged in the last 24 hours | Pruned while tagging, at most once an hour. A connected client keeps its tag however old, so a long-open TV or tab keeps getting its profile's events. |

Nothing that decides who watches reads these records: the viewer slots, the playback lane and the
"same profile on another device" rule live in the viewer sessions, per session, and are unchanged.
No migration: the table doesn't change, and the first purge at start removes the old rows. Code:
`internal/modules/profiles/infrastructure/sqlite/device_cleanup.go` and
`internal/modules/profiles/infrastructure/profilews/profilews.go`.

## Tests

- Go: `internal/modules/security/webapi/client_tab_identity_test.go` (a tab's own id, a reload, a
  restart, no way to take another browser's tab id, the websocket, clients without the header
  unchanged), `playback_links_test.go` (the cookie doesn't name the device of a playback link) and
  `internal/host/tab_identity_test.go` (a player event for tab A doesn't reach tab B).
- Web: `seanime-web/src/lib/server/client-id.test.ts` (a new tab asks once, a reload keeps the id,
  a duplicated tab gets a new one, the server unreachable, the old browser-wide id dropped).
- Device records: `internal/modules/profiles/infrastructure/sqlite/device_cleanup_test.go` (the
  touch times keep only the active devices and the throttle is unchanged, logout forgets a device's
  touch times, idle rows are purged while the active device and its session stay) and
  `internal/modules/profiles/infrastructure/profilews/tags_prune_test.go` (gone clients are
  forgotten, connected and recent ones keep their tags and get their profile's events).
