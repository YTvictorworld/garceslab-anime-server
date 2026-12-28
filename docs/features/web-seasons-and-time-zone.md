# Web: seasons row, time zone and live refresh
<!-- summary: The web anime page's seasons row, the per-profile Time zone setting for airing times, Upcoming cards like the TV's, the tag pill in the player and the refresh after a reconnect -->

The web interface does what the TV app already did in these places (issue #388).

## Seasons row

<img src="../images/web-seasons-row.webp" alt="The seasons row on an anime page, with the profile's progress" width="800"/>

An anime page shows **All seasons, in order** above the episodes (in the library, torrent and
debrid streaming views, like the TV, which shows it above its tabs; not in online streaming,
whose player is on the page): the franchise's seasons
("Season 1 · 2013", "Season 2 · 2017"...), then its movies, OVAs, specials, other ONAs and other
series, each group in release order. The open entry is highlighted and scrolled into view; each
card links to that entry's page and shows the profile's status and progress ("Watching · 50%",
"Completed"), or "Releasing" / "Not yet released".

- The order follows the same rules as the TV's (the same code, ported): the main line is the
  AniList PREQUEL/SEQUEL chain; TV, TV short and ONA entries on it are seasons (an ONA of fewer
  than 4 episodes is a special); side stories are grouped by format; an entry without a date
  takes the date of the chain entry before it. Adult entries are hidden unless the server's
  *adult content* setting is on.
- The web builds it from AniList's relations through `GET /api/v1/anilist/media-details/{id}`
  (proxied and cached by the server), walking the chain one entry at a time, two requests at
  once, at most 12 steps, 24 requests and 40 cards. Only the relations are kept, in memory for
  the session; what the page already loaded is reused.
- Seanime's **Relations** and **Recommendations** sections at the bottom of the page stay.

Code: `seanime-web/src/lib/seasons/franchise.ts` (rules, tests in `franchise.test.ts`),
`seanime-web/src/app/(main)/entry/_lib/use-anime-franchise.ts` (requests) and
`seanime-web/src/app/(main)/entry/_components/seasons-row.tsx`.

## Time zone

<img src="../images/web-time-zone-setting.webp" alt="Settings → User Interface → Time zone" width="800"/>

**Settings → User Interface → Time zone** (also in the Schedule's options, the cog) chooses
the zone the web shows airing times in: the Schedule calendar (which day an episode is on, and
its time), the Discover page's airing schedule, the anime page's "Episode N in 3 days · Tuesday,
9:25 PM", and the Upcoming cards.

- **Automatic** (the default) is the browser's own zone; the list shows which one it is.
- The choice is kept in the tab's memory, per tab (profiles are per tab), never in a storage
  shared by every tab: a change in a tab on one profile doesn't reach another tab on another
  profile. Entering a profile shows Automatic until its preferences arrive (and stays on
  Automatic if they can't be read); a zone picked while they load is kept and saved. A server
  without profiles keeps the choice in the browser's localStorage instead, read when the app
  starts.
- The choice follows the **profile**, on the TV too: it is one of the player settings the TV
  and the web share (`shared.timeZone` of `PATCH /api/v1/profiles/me/player-prefs`, an IANA
  name such as `America/Santo_Domingo`, or `""` for Automatic; see
  [Shared player preferences](profiles.md#shared-player-preferences)), so another browser or
  the TV signed into the same profile uses it too. A profile without a choice starts on
  Automatic. (Before #393 it was `web.timeZone`, apart from the TV's `tv.timeZone`; a profile
  saved then keeps its zone, the TV's first.)
- The server checks only that the value looks like a zone name; a zone the browser doesn't know
  is ignored (times use the browser's zone, and Settings says so).

Code: `seanime-web/src/lib/time-zone/time-zone.ts` (tests in `time-zone.test.ts`), the
setting in `seanime-web/src/lib/time-zone/profile-time-zone.ts` (tests in
`profile-time-zone.test.ts`), `use-app-time-zone.ts` and
`seanime-web/src/app/(main)/_features/profiles/profile-player-prefs-sync.tsx`; the server side
in `internal/modules/profiles/contracts/settings/player.go` and `player_shared.go`.

## Upcoming episodes

The **Upcoming episodes** cards (on the Schedule page, and the home's "Upcoming Library
Episodes" row) work like the TV's: only airing shows on the profile's **Watching** list that
it is caught up on (its progress is the last aired episode, i.e. one episode behind the one
that airs next), soonest first. Shows on the other lists (Rewatching, Paused, Planning,
Completed, Dropped) are not shown, as on the TV. Each card says when
the next episode airs, with a countdown that updates every minute ("in 5 h 20 min · Tue, Jan
5, 9:25 PM", in the chosen time zone), and "Out now" once it has aired. Seanime listed every
show on the lists with a next episode, also ones planned or far behind (those are in "Continue
watching" instead). Code: `seanime-web/src/lib/upcoming/upcoming-episodes.ts`.

## Episode tag in the player

The web player's top bar shows the episode's **CANON / FILLER / RECAP / MIX** tag next to the
episode number, from the same data as the episode cards (see [Episode tags](episode-tags.md)).

## Refresh after the connection comes back

When the live connection to the server drops and comes back (a server restart, a network cut),
the events sent meanwhile are lost. The web now reads again what they would have changed: the
server status, the lists and their progress, the library and Continue watching, the watch
history and resume positions, the open anime page and its episodes, the schedule and the
upcoming and missing episodes. Only what is on screen refetches at once; the rest is marked
stale. Not on the first connection, and at most once every 15 seconds (a reconnect within that
gap gets one refresh at its end). Code: `seanime-web/src/lib/server/reconnect-resync.ts`
(tests in `reconnect-resync.test.ts`) and `use-resync-on-reconnect.ts`, the same rules as the
TV's.
