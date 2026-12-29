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
| Duplicated tab | "Duplicate tab" (and, in some browsers, a link opened in a new tab) copies `sessionStorage`, id included. Each open tab holds a [Web Lock](https://developer.mozilla.org/docs/Web/API/Web_Locks_API) named after a random token kept with its id (never the id itself: any page of the site can list the locks); a tab that can't take the lock of the token it found (the original tab still holds it, after waiting up to a second in case it was just a reload) forgets that id and asks for a new one. In a browser without Web Locks a duplicated tab keeps the original's id, as all tabs did before. |
| Server restart | The secret that signs the proofs is kept in the data directory (`client-identity.secret`, made once with permissions 0600 and read on every start), so a tab's proof still verifies after a restart and the tab keeps its id and its profile. If that file is lost, the old proofs stop verifying and every tab gets a new id (and asks "Who's watching?" again). |

A tab's id is `<browser id>~<32 random hex characters>`, where the browser id is the client id
cookie (`Seanime-Client-Id`, HttpOnly). New ids are always made by the server, and a tab's id is
only ever kept with its valid signed proof. The cookie keeps the browser id: a tab's requests never overwrite it with
the tab's id, and every answer to a tab renews its expiry (one day), so a tab open for days still
holds the cookie its id is tied to.

Only the web app in a browser asks for a client id per tab: the server's own web build (which names
no platform) and the `web` build. The desktop apps (Electron, Tauri) and the `mobile` build don't
send `X-Seanime-Client-Tab` and keep the identity they had (`isBrowserBuild` in `client-id.ts`).

Code: `internal/modules/security/webapi/client_tab_identity.go` (the server's rules, used by the
client identity middleware in `middleware.go`) and `seanime-web/src/lib/server/client-id.ts` (the
tab's side); the requests wait for the id in `seanime-web/src/api/client/requests.ts`
(`ensureClientIdentity`), the websocket in `seanime-web/src/app/websocket-provider.tsx`.

## Security

Which tab ids the server takes:

- **A valid proof** (the same signed proof as every client, an HMAC with the server's secret): the
  id is the request's. Whoever holds a tab's current proof is that tab, as for any client. The
  proof is only ever given to the tab it was made for (in the answers to its own requests and its
  own websocket), and the tab keeps it in its own `sessionStorage`. The secret is kept in the data
  directory, so proofs verify across restarts; there is no other way to keep an id.
- **Nothing else.** A tab never takes an unsigned claim, not even from a trusted local address:
  without a valid proof the request gets a new id of its own browser. (Requests without
  `X-Seanime-Client-Tab`, the trusted local apps, still may name their id without a proof, as
  before; that older rule is tracked in issue #403.)
- A cookie that holds a tab id is never taken as a browser id.

A tab's id doesn't leak to the other tabs: the Web Lock that tells duplicated tabs apart is named
after a random token, not the id (any page of the site can list the locks). A tab whose stored id
came from an earlier test version of this change (which named the lock after the id) checks that
old lock once, so its duplicate is still told apart, and then uses a token.

An earlier version of this change let a tab resume its id after a restart with a proof whose
signature couldn't be checked (the secret was new on every start). Such a token could be forged, so
that path is gone; keeping the secret is what makes restarts work.

Known, from before this change (issue #403): a request without the tab header is still the device
its cookie names (the cookie's value isn't signed), and a trusted local app may name its id
without a proof.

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
  the browser's cookie, as before; the media routes they use don't depend on the tab and are
  reachable without a profile. The profile cookie belongs to the tab that picked the profile (its
  client id), not to the browser's cookie, so the requests the app makes itself to routes that need
  the profile send the tab's identity headers along with the profile: the API calls, the
  translated subtitle download, the local subtitle list of the external player links page
  (`medialinks/page.tsx`) and the memory, goroutine and CPU diagnostic downloads
  (`status.hooks.ts`).
- **The TV app, the mobile and desktop apps** don't send `X-Seanime-Client-Tab`, so their identity
  works exactly as before (the desktop and mobile builds of the web code keep their id in the
  window's session storage, and the server answers them by its old rules).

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
