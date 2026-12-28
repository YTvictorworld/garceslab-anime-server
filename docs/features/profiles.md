# Profiles
<!-- summary: "Who's watching?", avatars, PINs, per-profile data and player preferences, AniList import and JSON export, Recent changes -->

Garceslab Anime replaces Seanime's single AniList account with **local profiles**, like a
streaming service: everyone in the house picks their own profile on launch, and each profile
keeps its own data on your server. No profile needs an AniList account.

<p>
<img src="../images/web-whos-watching.webp" alt="Who's watching? on the web" width="49%"/>
<img src="../images/tv-whos-watching.webp" alt="Who's watching? on the TV" width="49%"/>
</p>

## Who's watching?

- The web interface (every page load) and the TV app (every cold launch) ask **Who's
  watching?**. With `SEANIME_PROFILES_ENFORCE=true` the server refuses user-data requests
  without a profile.
- A server without profiles starts with **Create your profile**: a name, an avatar, an
  optional PIN and an optional AniList import.
- Profiles can be created, renamed, given another avatar or colour, re-PINned and deleted on
  the web (**Settings → Profiles**) and on the TV ("Who's watching?" → *Edit*). Deleted
  profiles go to a **trash** and can be restored for 30 days.
- Clients send the profile's session token with every request (`X-Seanime-Profile`, or
  `?profile=` on the websocket). Sessions last at most 24 hours and end when the PIN changes
  or the profile is deleted.

<img src="../images/web-create-profile.webp" alt="Create your profile with the avatar catalog" width="700"/>

## Avatars

Avatars come from a catalog bundled with the server (`internal/modules/profiles/application/avatars`), generated
with DiceBear from styles under **CC0 1.0** and **CC BY 4.0** (Adventurer by Lisa Wischofsky).
Each entry in `catalog.json` carries its licence and source, the pickers show the credits the
CC BY styles need, and CI (`.github/scripts/check-avatars.go`) rejects avatars without a
licence. There are no uploads.

## PINs

A PIN (4 to 6 digits) is optional. After five wrong tries the profile is locked for five
minutes. A PIN stops someone entering your profile by mistake; it is **not** a security
barrier (anyone who can use the server can remove it from Settings → Profiles, and that shows
in Recent changes). The server password protects the server.

## What belongs to a profile

- The anime list (statuses, scores, progress, dates, rewatches, notes, private entries),
  **favourites**, **custom lists** and locally computed **stats**.
- "Continue watching", watch history and resume positions.
- Settings and theme, auto-select profile, and **player preferences**
  (`GET/PATCH /api/v1/profiles/me/player-prefs`): the settings the TV and the web **share**
  (subtitle and audio languages, "Skip filler and recaps", time zone; see
  [Shared player preferences](#shared-player-preferences)), the TV's own section (subtitle
  size, autoplay, next episode, skipping...) and the web player's own section (subtitle styles,
  volume, speed...; see [Web: seasons row, time zone and live refresh](web-seasons-and-time-zone.md)).
  The server stores them as the apps send them and has no defaults of its own: a missing value
  means the app's default.

### Shared player preferences

Four player settings are kept **once per profile** and apply on the TV and the web: change the
subtitle language on the TV and the web player uses it too (#393). Everything else (subtitle
size and style, volume, speed, quality...) stays per device.

They are the `shared` section of `GET/PATCH /api/v1/profiles/me/player-prefs`. Every field is
optional (missing = not saved yet: the device keeps its own value or default). A profile with
none of them answers `"shared": {}`; the key is always there, so a client can tell the server
has the section:

```json
{
  "shared": {
    "preferredSubtitleLanguages": "es-419,spa,es,eng",
    "preferredAudioLanguages": "jpn,jp,jap,japanese",
    "skipFillerEpisodes": true,
    "timeZone": "America/Santo_Domingo"
  },
  "tv": { "...": "the TV's own settings, plus a copy of the four above" },
  "web": { "videoCore": {}, "mediaCore": {} },
  "updatedAt": 1798000000
}
```

| Field | Type | Meaning |
|---|---|---|
| `preferredSubtitleLanguages` | string, up to 200 characters | Subtitle languages in order of preference, comma-separated (`es-419,spa,es,eng`) |
| `preferredAudioLanguages` | string, up to 200 characters | Audio languages in order of preference, comma-separated |
| `skipFillerEpisodes` | boolean | "Next episode" jumps over filler and recap episodes ([Episode tags](episode-tags.md)) |
| `timeZone` | string | IANA name (`America/Santo_Domingo`), or `""` for Automatic (the device's own zone); the server only checks the shape |

The names are the TV's. In the web player they are the video core's `preferredSubtitleLanguage`
and `preferredAudioLanguage`, the media core's `skipFillerEpisodes` and the Time zone setting.

- **Writing:** `PATCH {"shared": {...}}` changes the fields sent; the others stay (a field sent
  as `null` is left as it is, so one field can't be reset on its own: send the value the device
  uses by default). Any other field in `shared` is refused (400). `"shared": null` clears the
  four settings everywhere (also the device copies below), so each device goes back to its
  default.
- **Reading:** the subtitle-aware auto-select and the subtitle translation use the shared
  languages. So a profile that only set its languages on the web now steers the auto-select
  with them (before, only the TV's languages did; the web's were ignored).
- **The web** shows the player's default for a shared setting the profile doesn't have yet,
  never the value stored in the browser (it may be another profile's), and saves it only when
  the viewer changes it.

**Profiles saved before the shared section.** Nobody loses settings: when a field is missing from
`shared`, the server takes it from the device sections (`tv.*`, and the web's
`web.videoCore.preferredSubtitleLanguage`, `web.videoCore.preferredAudioLanguage`,
`web.mediaCore.skipFillerEpisodes`, `web.timeZone`). Both apps seeded a profile with their whole
snapshot, defaults included, so when the two copies disagree:

- the values are ranked: a real choice over an app's **current default** over a **previous
  default**, each value against **its own device's** defaults (the TV's hand-typed `eng` is a
  real choice even though `eng` was once a web default). Compared ignoring case and spaces:

  | Setting | Device | Current default | Previous defaults |
  |---|---|---|---|
  | Subtitle languages | TV | `es-419,spa,es,spanish,eng,en,english` | `eng,en,english` |
  | Subtitle languages | web | `es-419,spa,es,spanish,eng,en,english` | `en,eng,english` (2025-12-05 until Spanish first), `en,eng` (2025-10-19 to 2025-12-05), `eng` (2025-08-07 to 2025-10-19) |
  | Audio languages | TV | `jpn,jp,ja,japanese` | |
  | Audio languages | web | `jpn,jp,jap,japanese` | `jpn,jp,jap` (2025-10-19 to 2025-12), `jpn` (until 2025-10-19) |
  | Skip filler | both | off | |
  | Time zone | both | `""` (Automatic) | |

  The server remembers which device each shared value came from, so a later comparison uses that
  device's list; a value the current web wrote in `shared` is a default only when it equals a
  current default;

- between two values of the same rank, the TV's wins: the stored data has no time per device to
  tell which one changed last, and the TV's copy is the one the auto-select and the translation
  used until now.

Reading never writes; the next save stores the values worked out this way.

**TV apps written before the shared section** read and write only `tv`, so during the move:

- the stored `tv` section keeps only what the TV sent. When the preferences are read (`GET`,
  and the answer to a `PATCH`), a profile that has a `tv` section gets the four shared values
  copied into it, so such an app shows the values set on the web;
- a profile without a `tv` section doesn't get one made up: a TV app joining it sends its own
  values as its **first copy** (it does when the `tv` section has none of its settings), in two
  requests: the time zone alone, in either order. The server notes that the TV is seeding and
  which shared fields are still to come; those are first copies, for two minutes. A first copy
  replaces the shared value only when it ranks higher (above), so the TV's defaults don't
  replace a web choice and its real choices replace shared defaults. Until it enters the profile
  again, that TV keeps showing its own values. This note is internal: it is never sent to clients
  (not in the player preferences, the profile settings or the export);
- any other value it writes in `tv` changes the shared value when it differs from it (the TV
  sends only what changed; the same value changes nothing; a change back to a default counts).
  That includes a field a `tv` section saved by an older TV app doesn't have (TV 1.0 had no time
  zone): such a TV never sends its whole snapshot again, so its change is a real one;
- in one request, `shared` wins over `tv`, and `tv` over `web`.

**Web pages opened before the update** (a tab not reloaded yet) save `web.videoCore` and
`web.mediaCore` as whole objects, with their old copy of the languages and "skip filler" inside.
Those count only when the saved web copy has that field, still equals the shared value (nothing
changed it elsewhere since) and the tab's value differs from it. So such a tab changing the
subtitle size resends its old language unchanged and changes nothing, and once the TV changed a
value, an old tab can't put an older one back. Values that can't be shared (a language list over
200 characters) are skipped, and the rest of the tab's settings are still saved. Its
`web.timeZone` is sent only when the viewer picks a zone, so it counts. The current web page
reads and writes `shared` and leaves the four fields out of what it saves in `web`.

Code: `internal/modules/profiles/contracts/settings/player_shared.go` and
`player_shared_defaults.go` (tests in `player_shared_test.go`), the web side in
`seanime-web/src/app/(main)/_features/profiles/profile-shared-prefs.ts` and
`profile-player-prefs-sync.tsx`.

### One profile per tab on the web

Profiles are chosen per browser tab. The web player's settings are kept in the browser's
localStorage, which is one for all the tabs, and Seanime makes every tab follow the changes made
in another. With profiles on, a tab on a profile follows only the tabs **on the same profile**
(#390): otherwise a change in a tab on profile A reached a tab on profile B, which saved it into
B's profile (and, for the shared settings, onto B's TV). The browser's `storage` events don't say
which profile wrote, so they are ignored; each write is also announced on a `BroadcastChannel`
with the tab's profile, and only the tabs on that profile take it. Tabs on one profile have to
stay in step: the web section is saved as whole objects, so a tab that missed another's change
would save its old copy over it. Values a tab loads on entering the profile are not announced
(the other tabs have them, and it could cancel a change another tab is about to save), and a
value taken from another tab counts as saved in the taking tab, so it isn't saved again over a
change made on the TV in between. Without profiles every tab follows the others, as in Seanime.
Code: `seanime-web/src/lib/storage/other-tabs.ts` (tests in `other-tabs.test.ts`).

### Default subtitle languages: Spanish first

The web player and the TV app both default to **Latin American Spanish, then any Spanish,
then English**. The web player's list is `es-419,spa,es,spanish,eng,en,english` (Seanime's
was `en,eng,english`). Its matcher takes the first language in the list that the release has:
`es-419` matches tracks tagged `es-419`, and `spa` matches any Spanish track.

Profiles that used the web player before this change were saved with the old default. The
app can't tell that value from one typed in by hand, so a saved value **equal to the old
default** (same list, ignoring case and spaces) is treated as never customised and moved to
the new default **once**:

- **Per profile:** when the profile is entered in the web interface. Only the subtitle
  languages change (in `shared.preferredSubtitleLanguages` since #393, so the TV gets them too),
  and a marker (`subtitleDefaultVersion: 2`) is saved in the profile's `web.videoCore` through
  the normal player-prefs sync. After that, an English list chosen by hand stays.
- **Per browser (no profile sync):** the browser's settings read the same way, and they are
  saved with the marker the next time the player settings are saved.
- Any other value (`en,eng`, `jpn`, `spa,es`...) is never touched; it only gets the marker.

The TV app has the same default and the same rule for its own section; see the TV repository's
[docs/subtitles.md](https://github.com/YTvictorworld/garceslab-anime-tv/blob/main/docs/subtitles.md).

Details of favourites, the entry editor, custom lists and stats:
[profiles-phase3.md](profiles-phase3.md).

## Extensions

Extensions (plugins) are shared by every profile. Their list reads and writes act for the
profile that owns the playback they react to (the TV's viewer session, or the relayed
playback); without exactly one owner, writes are refused with `PROFILE_REQUIRED` and never
go to another profile. See [profiles-extensions.md](profiles-extensions.md).

## AniList is optional

AniList is used **anonymously** for public metadata (titles, covers, search, airing). A list can
be copied into a profile:

- **Public list** by AniList user name, from "Create your profile" or Settings → Profiles →
  Import.
- **Private list** with a one-time access token, used for that request only and never stored.
- **JSON**: every profile can be exported (`GET /api/v1/profiles/:id/export`) and imported back
  (`POST /api/v1/profiles/:id/import/json`), favourites included.

After an import the list lives on your server; nothing is sent back to AniList.

## Recent changes

**Settings → Profiles → Recent changes** lists who created, renamed, deleted, restored,
imported into or exported which profile, and who changed a PIN, with the time
(`profile_audit` table, `GET /api/v1/profiles/audit`). The same page has **Now watching**
(see [phase2-direct-play.md](phase2-direct-play.md)).

<img src="../images/web-settings-profiles.webp" alt="Settings → Profiles with Recent changes" width="800"/>

## Where it lives in the code

The profiles module, `internal/modules/profiles/` (see its
[README](../../internal/modules/profiles/README.md)): the service, PINs and tokens, the
middleware, the per-profile settings, the playback lane, the viewer sessions, the profile export,
the avatars and the profile endpoints. The per-profile lists are the library module's
(`internal/modules/library/`); profiles.db's schema is `internal/modules/profiles/infrastructure/store`. Every place
where profiles touch Seanime code is listed in
[internal/modules/profiles/HOOKS.md](../../internal/modules/profiles/HOOKS.md). Tests sit next
to each package (`go test ./internal/modules/profiles/... ./internal/host/`).
