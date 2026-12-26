# Subtitle-aware auto-select
<!-- summary: Auto-select that never plays another show with the same name (a live action) and prefers releases with the profile's subtitle language (probed tracks and hints in release names, releases TorBox hasn't cached yet); finding the episode file in season-named and single-file debrid releases; track codecs and the `trackprobe-stats` report -->

Debrid release names rarely say which subtitle languages a file has, so "auto-select" could
pick a release without subtitles in your language. Garceslab Anime checks.

## How it works

0. Before any language counts, auto-select checks that each release is **the same work** as
   the anime you asked for, not a live action or another show with the same name
   ([Is it the same work?](#is-it-the-same-work)). A release of another work is never
   auto-picked, whatever its subtitles.
1. Auto-select ranks the releases by name as before (resolution, release group, filters and
   scores of the profile's auto-select settings, cached releases first). A release whose
   **name** says it has a preferred subtitle language ("sub. español", see
   [Language hints in release names](#language-hints-in-release-names)) moves up past
   releases of the same or a lower resolution without one.
2. For a **debrid** stream it then reads the MKV header (EBML header, SeekHead, Tracks;
   attachments and clusters are skipped) of up to `SEANIME_AUTOSELECT_PROBE_TOP` (default 4)
   **cached** candidates over HTTP Range, those whose name hints at a preferred language
   first. TorBox gives a link to one file of a cached torrent (`add_only_if_cached`, never a
   download), which is removed again unless it is the pick. Right after adding it, TorBox
   can answer "not found" for a moment; that counts as "not listed yet" and is polled again,
   up to 6 times every 0.5 s (#85). While no candidate has the first
   preferred language, up to 2 more are checked ([Limits](#limits)).
3. Among candidates with the **same resolution**, it prefers the highest-ranked one that has a
   preferred dub language, else a usable subtitle track (see below) in a preferred subtitle
   language. A candidate whose header couldn't be read counts by its name's hint, else by its
   source ([When a file can't be read in time](#when-a-file-cant-be-read-in-time)). Otherwise
   the name-based choice stays.
4. An **uncached** release (not ready on TorBox, so it can't be probed) counts by its name.
   When it has a better language than every cached candidate, the profile's setting decides
   ([Releases that aren't ready yet](#releases-that-arent-ready-yet)).

### Ranked for the device, never dropped (#100)

Since #100 (plan §6) the candidates are **ranked by how they play on the device that starts the
stream**, and nothing is left out for its codecs or its subtitle language any more:

1. **Plays here cheaply:** the device plays the file as it is, or the server only repackages it
   or converts its audio (no conversion slot, no GPU). These are one group.
2. **Within it, subtitles:** a track in a preferred language the device draws as it is (the TV:
   text or ASS; a browser also draws image subtitles such as PGS); then a text track in a
   language translation turns into Spanish (English, French); then other text tracks; then an
   image track in a preferred or translatable language (which OCR turns into text); then none.
   A preferred dub still comes first.
3. **Then the files that need their video converted** (Hi10p on the TV, HEVC in a browser
   without HEVC), by the same subtitle order. A file whose tracks weren't read ranks between the
   two groups.
4. Within each, the language order below and today's order; playing directly before being
   repackaged only as the last tie-break.

How a file plays comes from the **same decision ladder as the start** (quality "original"), run
on the probed header: the start sends the device's capability profile (a browser's, or none for
the TV and old clients, which get the TV preset). The probe reads only the header, so it doesn't
know the file's seek index: a file is assumed seekable enough to be repackaged, and one without a
usable index is found at the start, which then converts it. Probing stops early only at a
candidate with the first preferred language **that plays here without a conversion**; a
first-language file that needs a conversion (or whose fit is unknown) doesn't end the search
within the base budget, but no extra candidates are probed for it.

The auto-select profile's **"require language"** and **"require codec"** no longer drop the
releases whose name doesn't show them: those rank after the ones that do. Explicitly excluded
terms (`ExcludeTerms`) still exclude.

The log line says how each checked file plays: "plays as it is", "repackaged", "needs
conversion". Code: `releases/domain/device_rank.go` (the rules), `autoselect/track_select.go`
(`place`, `better`), `playback/application/debridstream/device_rank.go` (the fit from the
ladder). Tests: `device_rank_test.go` in both, `track_device_rank_test.go`,
`TestRequiredLanguageAndCodecRankInsteadOfDropping`.

### Which language wins

The preference is an **ordered list**. With the TV's default `es-419, spa, es, spanish, eng,
en, english` (Spanish, then English), a release with Spanish subtitles beats one with only
English subtitles, which beats one with neither; ties go to the higher-ranked release. Dub
languages are ranked the same way and always beat subtitles.

Probing stops early only when a candidate has the **first** preferred language. A candidate
with a later one (English, here) doesn't end the search: the next candidates are checked,
within the usual limits (`SEANIME_AUTOSELECT_PROBE_TOP`, the time budget, a 429).

### Which subtitle tracks count

A subtitle track counts for "has Spanish subs" only if the TV can show it as the main
subtitle in direct play:

- a **full** track: not forced, and its name has none of the ignored labels of the TV
  settings (default `signs, songs`), as the TV skips those too;
- a **text** track: ASS/SSA, SRT (`S_TEXT/UTF8`, `S_TEXT/ASCII`) or WebVTT. **Image tracks
  (PGS, VobSub, DVB) don't count**, because the TV can't render image subtitles in direct
  play; a release with Spanish only as PGS is treated like one without Spanish, and never
  preferred over one with Spanish text. The rare text formats USF and HDMV TextST, and unknown
  codecs, don't count either.
- Tracks from **v1 cache entries** have no codec (see [Cache versions](#cache-versions)):
  they count as before codecs were recorded (any full track in the language), so nothing is
  probed again.

Language regions aren't told apart: `es-419` (Latin America), `es-ES` and `spa` are all
Spanish, for the preference and for the tracks. The TV picks the regional track itself.

### Log lines

The decision line says what was **found**, never just the preference:

```
INF autoselect > Kept [Group] Show - 01 (1080p).mkv (has spa subs)
INF autoselect > Picked [B] Show - 01 (1080p).mkv (has spa subs) over [A] Show - 01 (1080p).mkv (eng, spa(pgs) only)
INF autoselect > Picked [B] Show - 01 (1080p).mkv (has eng subs) over [A] Show - 01 (1080p).mkv (no subs); no checked candidate has spa subs (3 checked)
INF autoselect > No checked candidate has spa subs (3 checked), keeping [A] Show - 01 (1080p).mkv (eng only)
```

After the decision, one summary line lists each checked release with what it has, and the
uncached releases that count by name:

```
INF autoselect > Track check summary: [A] …: eng subs; [B] …: timed out; [kotopi] …: spa subs by name, not cached checked=3 timedOut=1 uncachedWithLanguage=1 ms=7210
```

A release whose tracks couldn't be read says **why**: which step it was in and for how long
(`timed out after 8.0s getting a link from TorBox`, `cut off by the time budget after 2.4s
reading the file header`, `failed after 0.4s finding the episode file`), then what its name or
source promises (see [When a file can't be read in time](#when-a-file-cant-be-read-in-time)):

```
INF autoselect > Track check summary: [DKB] …: timed out after 8.0s getting a link from TorBox; Show.S01E09.1080p.CR.WEB-DL…-VARYG.mkv: timed out after 8.0s getting a link from TorBox, spa subs likely (CR release) checked=2 timedOut=2 cutOff=0 uncachedWithLanguage=0 ms=9010
INF autoselect > Picked Show.S01E09.1080p.CR.WEB-DL…-VARYG.mkv (spa subs likely (CR release)) over [DKB] … (unknown: timed out after 8.0s getting a link from TorBox); no checked candidate has spa subs (2 checked)
```

`timedOut` counts candidates stopped by their own 8 s limit, `cutOff` those stopped by the
time budget. Each probe line (`trackprobe > Subtitle tracks`) also has its duration (`ms`), and
the DEBUG line `Could not read the tracks of a candidate` has the step (`step`) and `ms`.

In parentheses after a release: its subtitle languages, a language whose tracks all don't
count marked with why (`pgs`, `vobsub`, `forced`, `signs`); `no subs`, `not mkv` or
`unknown` (the probe failed).

The preferred languages come from the requesting **profile's TV player settings**, else from
its auto-select profile's languages; without either, nothing is probed. Language codes, IETF
tags and names are normalised (`spa`, `es-419`, "Español", "Latino" and "Castellano" are all
Spanish).

While it checks, the requesting device (only that one) shows "Checking subtitle languages…
(2/4)". The decision is logged at INFO level without links.

## Is it the same work?

Providers match releases by **title and SxxEyy**, and the names rarely carry a year. A search
for *Yu Yu Hakusho* (AniList 392: 1992, 112 episodes of 24 min; AIOStreams → Comet, IMDb
tt0185133) also returns the **2023 Netflix live action** of the same name (5 episodes of
~50 min). On 2026-11-29 the live-action episode
`Yu.Yu.Hakusho.S01e01.Ita.Eng.Spa.Jap.1080p.h265.10bit.SubS-Me7alh.mkv` had Spanish subtitles,
the anime releases didn't, and the TV played live-action actors. For episode 3 the only 1080p
release was the live action. The same can happen with *One Piece* (2023), *Cowboy Bebop*
(2021), *Bleach* (2018), *Fullmetal Alchemist* (2017), *Ghost in the Shell* (2017), …

So every auto-select (debrid and torrent, including "Wait for the release with my language")
gives each release one of four verdicts, **before** the language preferences:

| Verdict | Means | Ranking |
|---|---|---|
| another work | rejected | never auto-picked |
| suspicious | a sign of another work | below every other release; picked only when nothing else is left |
| unknown | nothing tells | as before |
| same work | confirmed | above unknown ones when the results show another work (always for a movie) |

The layers, in this order (a rejection wins over a confirmation, except as noted):

1. **Source.** An anime-only provider or indexer confirms: Seanime's `nyaa`, `animetosho`,
   `seadex` providers, and the indexers Nyaa / NyaaSi, nekoBT, AnimeTosho, AniDex, TokyoTosho,
   AnimeBytes, SeaDex, ACG.RIP. So does an anime streaming service: Crunchyroll, HIDIVE,
   Funimation, Wakanim, ADN, AnimeLab, from the provider's `network` field or from a **WEB**
   release name (`CR WEB-DL`, `HIDI`, `FUNi`). Netflix, Amazon and Disney+ carry live action too,
   so `NF`/`AMZN`/`DSNP` don't confirm. General trackers (1337x, TorrentGalaxy, ilCorSaRoNeRo,
   MagnetDL, Knaben without another hint) are "unknown" and must pass the other checks. Nyaa has
   a "Live Action" category, but AIOStreams doesn't pass the category, so it can't be used.
2. **Name.** A live-action word rejects: `Live Action`, `Live-Action`, `LiveAction`, `JDrama`,
   `Dorama`, `(Drama)`. Most live-action names don't say it, so this only ever rejects. A
   **year** in the title part of the name (before `SxxEyy`, `E01`, `1080p`; years that are
   part of the anime's own titles don't count) is compared with AniList's dates:
   - the entry's own start year ±1 → confirms (`Yu Yu Hakusho (1992)`);
   - **movie**: any other year → rejects (`Fullmetal.Alchemist.2017` for the 2011 film);
   - **series**: a year **inside its run** (start-1 … end+1, or next year while it airs)
     says nothing; a year **after its run** rejects: a later remake or live action of a
     finished anime (`Hunter x Hunter (2011)` for the 1999–2001 series, `Yu.Yu.Hakusho.2023`
     for the 1992–1995 one). A year **before its start** needs AniList's relations, because
     Sonarr/TVDB names carry the franchise's first year (`Spy x Family (2022) - S03E01` for
     Season 3, 2025; `Bleach (2004) - S17E14` for Thousand-Year Blood War, 2024) but remakes
     are anime too, from the same sites and with the same episode length (`Hunter x Hunter
     (1999)` for the 2011 series, `Fullmetal Alchemist (2003)` for Brotherhood, Fruits Basket
     2001/2019, Shaman King 2001/2021, Urusei Yatsura 1981/2022, Dragon Quest: Dai 1991/2020,
     Hellsing/Hellsing Ultimate). So an earlier year is **accepted only when it is the start
     year (±1) of an entry reachable through PREQUEL/PARENT relations**, and rejected otherwise
     (the log names the ALTERNATIVE entry it matches, "another version of this anime"). The
     relations are loaded from AniList only when a name has such a year: the media's own
     relations come with it, each earlier season is one request, within **3 s**, cached for 24
     hours. When they can't be loaded (error, timeout), earlier years are accepted as before
     and one INFO line says so.

   A year rejection **overrides the source**: a release from Nyaa with the year of another
   version is another work. Rejections (live-action words, year, length) always come before
   the confirmations (source, year).

   A live action that came out while the anime still airs (One Piece 2023 vs the 1999 anime)
   passes the year rule; the length check catches it.
3. **Length** (series only: TV, TV_SHORT, ONA, OVA). The episode file's length, from the
   provider (AIOStreams' `duration`) or from the MKV header (the Segment Info's `Duration`,
   read by the same probe as the tracks), against AniList's episode length, **±35 %**:
   anime episodes are 23–25 min for AniList's "24", edits and ONA/OVA averages vary up to
   ~25 %, and a same-named live action runs about twice as long (24 min → 15.6–32.4 min
   accepted). A fit confirms, a misfit rejects, with one exception: the **first and last
   episodes** are often double-length (premieres, finales), so there a misfit only rejects
   when another release of the same episode fits, and never one from an anime-only source.
   **Movies skip this layer**: an anime film (~100 min) and its live-action film (~110 min)
   overlap; for a movie the year is the signal, and a movie release without a year ranks
   below one whose year matches.
4. **Pack range** (series only). A pack from episode 1 to N (`S01e01-05`) of a **finished**
   show with more than N episodes, where no season of the episode metadata has N episodes,
   is **suspicious**: Yu Yu Hakusho has 112 episodes in seasons of 25, 41, 28 and 18, so a
   5-episode season is the live action. Partial batches exist (the first 6 episodes of a
   12-episode show) and an airing show's packs are always partial, so this never rejects and
   never applies to an airing show.

Then the language preferences decide among what's left, as described above.

**Unknown length.** A release that wasn't read (not cached, MP4, the header timed out, no
`Duration` in it) is neither rejected nor confirmed by its length. To keep an unread live
action from winning just because the anime releases weren't read either, the **pick** is
checked before it is used: when its length is unknown and it is cached, its header is read
first (within the same time budget as the subtitle step, 10 s + 5 s). A cached candidate
whose length can still be read ranks like a confirmed one until it is read. If the pick turns
out to be another work, the next release of the list that isn't is used (up to 4 tried; the
list is ordered same work, unknown, suspicious). Uncached releases can't be read before they
are downloaded: one is only **waited for** ("Wait for the release with my language") when
nothing in the results points to another work, or when its source or year confirms it.

**Nothing left.** When every release found is another work, nothing is played and the TV
says: *"only videos of a different show with the same name were found (for example a
live-action series), so nothing was played. Choose a release by hand"*.

**Manual pick.** Choosing a release by hand is never checked: you chose it.

**What it still can't tell apart:** a live action released while the anime still airs when
its length can't be read (One Piece 2023 with the probe step off or a header that can't be
read); an older version named with the year of a later season of the remake's franchise, or any
earlier year when AniList's relations can't be loaded (then earlier years are accepted);
releases of another version **without a year** (only the length could tell, and remakes have
the same length); a live action with the **same year** (rare: remakes come
later), the **same length** (a 24-min live action of a 24-min anime) and **no year** in the
name, from a general tracker, whose header can't be read; and a mid-season episode that is
really double-length (rejected when its length is read). When AniList's episode length is
wrong for a show (it is an average for ONAs with uneven episodes), every release can be
rejected: the TV then shows the message above and a manual pick still works.

**Data from the provider.** The AIOStreams extension (`aiostreams-torrent-provider` 0.10.3)
gets `indexer`, `parsedFile.network` and `duration` (ms) from AIOStreams' `/api/v1/search`
but drops them; the server reads them from three optional fields of the torrent result,
`indexer`, `network` and `durationMs`. Until the extension sets them, the check uses the
name, the year, the MKV header and the pack range. The extension change is three lines in
`toAnimeTorrent`:

```js
indexer: result.indexer ?? void 0,
network: result.parsedFile?.network ?? void 0,
durationMs: typeof result.duration === "number" && result.duration > 0 ? Math.round(result.duration) : void 0
```

The extension is installed by hand on the server (it isn't part of this repository), so this
step is done by the server's admin; without it nothing breaks.

**Logs.** One INFO line lists the releases rejected or found suspicious by name
(`Same-work check: <name>: another work (year 2023 in the name, the anime is from 1992)`), the
track check summary says `another work: 50 min, the anime's episodes are 24 min`, and a
replaced pick says `Picked <name> instead of <name>, which is another show with the same name
(…)`. Names only, never links.

## Language hints in release names

Some releases say their subtitle language in the name, e.g. the Spanish fansub
`[kotopi] Nia Liston: The Merciless Maiden - 08 (WEB 1080p) (sub. español) | Kyouran Reijou Nia Liston`.
That is known instantly, also for a release TorBox hasn't cached yet. The parser
(`language_hints.go`) is conservative:

| Counts | Examples |
|---|---|
| a subtitle word next to a language, anywhere | `sub. español`, `sub español`, `subs español`, `Spanish Subs`, `ENG SUB`, `(sub. português)` |
| subtitle markers | `VOSE` (Spanish), `VOSTFR` (French), `ESub` (English, ToonsHub) |
| a language name, in brackets or after the episode/resolution part | `[Español]`, `[Spanish]`, `[Latino]`, `[Castellano]`, `….1080p.WEB.SPANISH.mkv` |
| short Spanish markers, in brackets or after the episode/resolution part | `[ESP]`, `[SPA]`, `[LAT]`, `[CAST]` |
| Spanish IETF tags | `es-419`, `es-LA`, `es-MX`, `es-ES` |

Doesn't count: words inside other words (`ESPN`, `Espada`, `Castle`, `[SubsPlease]`); a
language in the show title (`Latino Heat - 03`); bare language names when the name talks
about the audio (`Dual Audio`, `Dub`, `Doblaje`), as `Latino` then usually means the dub;
Japanese (the audio of nearly every release). A name marked **multi-subtitle** (`MultiSub`,
`Multi-Subs`, `MSubs`, `Multiple Subtitle`) gives **no** hint at all: it says there are
several languages, not which.

Languages go through the same canonicalisation as the tracks (`Español`, `Castellano`,
`Latino`, `es-419` are all Spanish).

How a hint is used:

- **Ranking**: the release moves up past releases with a weaker or no hint, never past one with
  a better resolution (a hint can't make a lower resolution win).
- **Probing**: cached hinted releases are checked first (right after the name-based choice).
- **Real tracks always win.** A probed release counts by its tracks: if they have no usable
  Spanish text track (only PGS, only forced, none), the hint is ignored. A release whose
  header couldn't be read (timeout, error, not MKV) counts by its hint; at the same language
  a confirmed release beats one only promised by its name.
- **Uncached releases** count by their hint only.

## When a file can't be read in time

A cached candidate that was checked but whose header couldn't be read (its own limit, the
time budget, an error) counts, in this order, by:

1. a language in its **name** ([Language hints](#language-hints-in-release-names)), as before;
2. its **source**: a `CR`/`Crunchyroll`, `DSNP` or `NF`/`Netflix` **WEB** release (`WEB-DL`,
   `WEBRip`) counts as "Spanish, English, Portuguese, French and German subtitles likely"
   (`spa subs likely (CR release)`). In the production probe cache (December 2026) every CR
   (16) and DSNP (4) WEB file had Spanish and English text tracks. Sources that vary or lacked
   Spanish there get no guess: AMZN (*Nia Liston*: no Spanish), BILI/Bilibili (English,
   Indonesian, Thai, Chinese), ADN, HIDIVE (English only);
3. a **multi-subtitle name** (`MultiSub`, `Multi-Subs`, `MSubs`; not `Multi-Audio`): only a
   tie-break between candidates that are both unknown, as it doesn't say which languages.

At the same language, real tracks beat a name hint, which beats a source guess. A guess is
never used for a release whose tracks were read (they always win), for one that wasn't
checked, nor for an uncached one (those count by their name only).

## Releases that aren't ready yet

A new episode of a fansub is often not cached on TorBox yet, so it can't be probed nor
started instantly (TorBox must download it first: seconds to minutes). The auto-select
setting **"When my subtitle language is only in a release that isn't ready yet"** (web:
Settings → auto-select → Special Preferences; per profile, `uncachedLanguage` in the
auto-select profile) decides what happens when an uncached release (same resolution as the
name-based choice) has a better subtitle language than every cached one:

![The setting in the web auto-select settings](../images/autoselect-uncached-language-setting.webp)

| Option | What happens |
|---|---|
| **Start instantly with another release** (default, `instant`) | The best cached release for the highest preferred language available starts right away (Spanish, else English, …, else the name-based choice). One INFO line says why, and the TV shows "Spanish not ready yet, playing with English" for a moment. |
| **Wait for the release with my language** (`wait`) | The uncached release is picked. TorBox downloads it while the TV shows "Downloading the Spanish release… 37%". If it isn't ready within `SEANIME_AUTOSELECT_LANGUAGE_WAIT` (default 3 min), or its progress doesn't move for 45 s, the best cached release starts instead and the reason is logged. When TorBox can't read the release's file list before it is added (common for a fresh release), it is added first and the TV shows "Waiting for the release's files…"; that time isn't counted as the language wait's stall, but a download that stops moving for 45 s still falls back ([debrid-stream-start.md](../architecture/debrid-stream-start.md#releases-whose-file-list-torbox-cant-read-yet-74)). |

**Why "start instantly" is the default:** pressing play should start playback in seconds.
How long a download takes depends on the swarm (a fresh fansub may have few seeders), and
the wait happens every time the episode is new. English subtitles on a cached release are
usually there, and the next play of that episode finds the Spanish release cached. Owners who
always want their language can choose "wait"; its time limit and fallback keep it bounded.

With "wait", the waited-for torrent stays in the TorBox account after a fallback, so TorBox
keeps downloading it and the next play can find it cached. When nothing at the resolution is
cached, the uncached choice stays as before (TorBox prepares it, without a limit).

Log lines (INFO, names only, never links):

```
INF autoselect > Spanish release "[kotopi] Show - 09 (WEB 1080p) (sub. español)" isn't ready on TorBox (not cached); started "Show.S01E09.1080p.ADN.WEB-DL…-VARYG.mkv" with English subtitles instead (profile order: spa > eng)
INF autoselect > Spanish release "[kotopi] Show - 09 (WEB 1080p) (sub. español)" isn't ready on TorBox (not cached); waiting for it, falls back to "Show.S01E09…-VARYG.mkv" (eng, ger, fre only) if it isn't ready in time
INF debridstream > TorBox did not prepare the Spanish release "[kotopi] Show - 09 …" (no download progress for 45s (at 0%)); starting "Show.S01E09…-VARYG.mkv" instead
```

The first two also go to the auto-select log of the web UI.

## Track codecs

Each probe also records, per track, the Matroska **track number** and **`CodecID`**, and for
subtitle tracks a **kind**:

| Kind | CodecIDs |
|---|---|
| `text` | `S_TEXT/ASS`, `S_TEXT/SSA` (and the old `S_ASS`, `S_SSA`), `S_TEXT/UTF8` (SRT), `S_TEXT/ASCII`, `S_TEXT/WEBVTT`, `D_WEBVTT/*`, `S_TEXT/USF`, `S_HDMV/TEXTST` |
| `image` | `S_HDMV/PGS`, `S_VOBSUB`, `S_DVBSUB`, `S_IMAGE/BMP` |
| `unknown` | no `CodecID`, or any other (`S_KATE`, `S_ARIBSUB`, …) |

Auto-select uses them to count only subtitles the TV can show (text, not images; see
[Which subtitle tracks count](#which-subtitle-tracks-count)). They also matter for the planned
**subtitle translation**: a text track can be
read and machine translated as is, an image track (PGS, VobSub, DVB) would need OCR first. The
report below tells how many releases have only image subtitles, which decides whether OCR is
worth its own phase.

Every probe (not a cache hit) logs one INFO line with the file name (never the link):

```
INF trackprobe > Subtitle tracks file="[Group] Show - 01 (1080p).mkv" tracks="en:ass, es:ass, fr:pgs" audio="ja:aac"
```

Languages are the normalised keys (`es-419` → `es`, `und` when unknown); a forced track is
marked `(forced)`, and `tracks="none"` means no subtitle track.

### Report

`seanime trackprobe-stats` reads the cache directory (read only) and prints, instead of
starting the server: the number of probed files; MKV files with a text subtitle, with image
subtitles only, without subtitles, with only unknown codecs, and v1 entries without codecs;
tracks and files per subtitle and audio `CodecID`; subtitle tracks per language × kind; and the
files with image subtitles only. In the image:

```sh
docker exec garceslab-anime /app/seanime trackprobe-stats          # text
docker exec garceslab-anime /app/seanime trackprobe-stats --json   # JSON
```

It finds the cache like the server does (`$SEANIME_DATA_DIR/track-probe`, else
`~/.config/Seanime/track-probe`, `/home/seanime/.config/Seanime/track-probe` in the image);
`--datadir DIR` or `--dir DIR` point it elsewhere. The output has release file names, so
keep it private. Example (made-up data):

```
Probed files:                     5
Not MKV:                          0
MKV files:                        5
  with a text subtitle:           2  40.0%
  image subtitles only:           2  40.0%
  no subtitles:                   1  20.0%
  unknown subtitle codec:         0  0.0%
  codec not recorded (v1 entry):  0  0.0%

Subtitle codecs  tracks  files
  S_HDMV/PGS     3       2
  S_TEXT/ASS     2       1
  S_TEXT/UTF8    1       1
  S_VOBSUB       1       1

Audio codecs  tracks  files
  A_AAC       5       5

Subtitle tracks by language  text  image  unknown
  en                         2     2      0
  es                         1     1      0
  fr                         0     1      0

Files with image subtitles only (2):
  [Group] Show - 03 [BD 1080p].mkv [torbox 01234567] en:pgs, es:pgs
  [Group] Show - 04 [DVD].mkv [torbox 01234567] en:vobsub
```

A file counts as "with a text subtitle" if any of its subtitle tracks is text (even a forced
one), and as "image subtitles only" if it has subtitles and all of them are images. Expired
entries are counted too (a file in a torrent never changes).

## Limits

- At most 2 MiB per file. Each candidate (its file, link and header) has **8 s**.
- **Side by side when slow** (#70): checking a TorBox candidate that isn't in the account yet
  is a chain of API calls (list the account, add the torrent with `add_only_if_cached`, wait
  until it's ready, ask for a link, 2–3 Range requests), which took 3–5 s in production
  (adding a torrent 0.6–5.1 s, a link 0.4–2.8 s). Checked one after another with 3.5 s each,
  about half were cut off just before the end and the 10 s budget fitted fewer than 3, so in
  the worst case nothing was learnt. Now, when a candidate has run for **1 s** without an
  answer, the next one starts next to it, up to **3 at once**; the next one also starts as
  soon as the running ones are done. Fast candidates (cache hits, quick hosts) still run one
  after another, so nothing more is asked of TorBox than before when the answer comes quickly.
  When a candidate has the first preferred language and every candidate ranked above it is
  done, the others are stopped (`not needed (stopped)` in the summary) and their probe torrents
  removed.
- **10 s** for the first 4 candidates: no candidate starts after it, and none runs past it.
- **Extension:** while no candidate has the **first** preferred language (Spanish) and the 10 s
  aren't spent, up to 2 more candidates (6 in all) are checked, and nothing runs past 15 s.
  When Spanish is found, probing stops; when the first 4 already took 10 s, there's no
  extension. One INFO line says when it starts.
- Link requests at least 500 ms apart, also for candidates that run side by side; a 429 from
  the debrid service or the file host stops probing (and the candidates still running).
- Results are cached per (provider, info hash, file path) in `<data dir>/track-probe` for 180
  days, one JSON file per file, named by a hash of the key.

### Cache versions

| Version | Per track |
|---|---|
| v1 (no `version` field) | languages, name, forced flag |
| v2 (`"version": 2`) | also `number`, `codecId` and, for subtitles, `kind` |
| v3 (`"version": 3`) | also the file's length, `durationMs` (from the Segment Info; absent when the header has none) |
| v4 (`"version": 4`, #100) | also the first video track (`video`: `codecId`, `codecPrivate`, `width`, `height`) and the audio tracks' `channels`, for the device ranking |

A **v1 entry is kept**: auto-select still reads it as a hit and decides as before codecs were
recorded (any full track in a preferred language counts, whatever its codec), so
no file is probed again (that would cost a debrid link and Range requests for languages it
already has). `Cache.Get` returns it with `Tracks.CodecsUnknown` set, so a future caller that
needs codecs (subtitle translation) can probe that file again and store a v2 entry over it.
Every new probe writes v3, and v1 entries also expire after 180 days. The report counts v1
entries with subtitles as "codec not recorded"; to collect codecs for them sooner, delete
those entries (or the whole `track-probe` directory) and they are probed on the next
auto-select.

A **v1 or v2 entry has no length**: `Cache.Get` returns it with `Tracks.DurationUnknown` set.
Everything else reads it as before; only the [same-work check](#is-it-the-same-work), when it
needs that file's length, reads the header again and stores a v3 entry over it (the
live-action episode of the 2026-11-29 bug is such a v2 entry). A v3 entry without
`durationMs` is not read again: its header simply has no length.

A **v1, v2 or v3 entry has no video track**: `Cache.Get` returns it with `Tracks.VideoUnknown`
set; when the device ranking needs its fit, its header is read again and the v4 result replaces
it (as the same-work check does for the length).
- Torrent streams are not probed (that would need data from peers).

## Finding the episode file

The candidates' file lists come from TorBox's cache check, and the analyzer no longer fetches
the AniList relation tree for them; see
[debrid-stream-start.md](../architecture/debrid-stream-start.md) (#43).
A debrid file's ID is its path in the torrent.

Before any probing, auto-select must find the file of the requested episode in each candidate
torrent. The torrent analyzer parses the file names (video files only: `.nfo`, `-thumb.jpg`,
subtitles and other extras are ignored) and matches them to the **AniDB episode**. For an
AniList entry with absolute numbering (Bleach, 1–366; ONE PIECE) a release named by season,
`Bleach.S05E07.Episode.98….mkv`, used to be read as season 5 / episode 7 and never matched
episode 98.

Since #150 the analyzer itself maps such names, for every user of a release's files (auto-select,
a release picked by hand, torrent streaming): a file named with a season of 2 or more
(`One.Piece.S04E07…`) gets the AniDB episode that the episode metadata places at that
season/episode (54), when the entry's main episodes span two or more seasons of the metadata and
exactly one of them sits there. A per-season entry ("2nd Season", all its episodes in season 2)
keeps `S02E03` as episode 3, season-1 and absolute names (`- 054 -`) are read as before, and only
files with a later season read the metadata (rule: `AbsoluteEpisodeAt` in
`internal/modules/releases/domain`). When a release picked by hand still has no file for the
episode and its files are named by season, the error says so ("its files are numbered by season
and episode (S04E07), and the episode list doesn't say which of them is episode 54; choose
another release") instead of a bare "could not find episode 54 in torrent".

For a **debrid** stream, when the analyzer finds no file, these rules are tried in order. Each
one picks a file only when exactly one file qualifies; otherwise the torrent is skipped with
"episode not found", as before.

| Rule | Picks | Unless |
|---|---|---|
| Single video file | the torrent's only video file (as the P2P path always did) | the provider flagged the release as a batch; the name holds two episodes (`S05E07E08`); an absolute marker names another episode (`Episode.99`); its season/episode differs from the metadata's (`S05E08` when 98 is S05E07); or it has another episode number without a season (`- 097`) |
| Season/episode from episode metadata | the file named with the season/episode the server's episode metadata (AniZip-style `seasonNumber` / `episodeNumber` per AniDB episode) gives the requested episode, e.g. 98 → S05E07, from the file name or a `Season 05` folder | the metadata has no season/episode for it, or two main episodes share it |
| Explicit absolute marker | the file whose name says `Episode.98`, `- 098 -` or `(98)` for the requested episode (years like `(2004)` are ignored, and so is `Episode 07` next to `S05`) | the name also has a marker for another episode, or its season/episode contradicts the metadata |

The single-file rule applies whether the torrent came from the batch or the single-episode
search: auto-select merges both result lists (deduplicated by info hash), so a torrent doesn't
know which search found it. A torrent with one video file can't hide a wrong file in a batch,
and the "unless" checks above reject a lone file of another episode.

When a rule is used, one INFO line is logged:
`autoselect > Selected debrid file with a fallback rule file=… episode=98 rule="single video file"`
(the file name only, never a link).

### Files of another season (absolutely-numbered entries)

The analyzer has the opposite problem too: it gives `Bleach - S05E07` AniDB episode **7**
(season ignored), so for absolute episode 7 a season pack or a complete series could return
S05E07, which is really episode 98. Before an analyzer match is accepted, in the debrid path
and in the P2P path (`selectFileFromTorrentClient`, including its single-file shortcut), a
**season guard** rejects such files:

- **When it applies.** The episode metadata maps the requested episode to one season/episode
  (complete and unique, as for the fallback rules above), and the entry is **absolutely
  numbered**: its main episodes span two or more metadata seasons (Bleach: seasons 1–16). A
  per-season AniList entry ("2nd Season", 12 episodes) has all its episodes in one season
  (S02E01–S02E12), so it gets no guard and `S02E01` stays episode 1. Without metadata, or when
  the mapping is missing or ambiguous, nothing changes and nothing new is logged.
- **What it rejects.** A file whose name or season folder (`Season 05/…`) carries an explicit
  season **above 1** and an episode, when that season/episode isn't the requested episode's
  and the metadata places another main episode of the entry there. For absolute 7 (S01E07),
  `S05E07` (= 98) is rejected; for absolute 98 it is accepted (through the fallback rules).
  Files without a season and season-1 files are never rejected, nor are positions the
  metadata doesn't know (an absolute `Bleach - 098` inside a `Season 05` folder).
- **Then.** The next file the analyzer matched is tried (S01E07 in a pack with both); if none is
  left, the debrid fallback rules run (they never pick a contradicting file) and otherwise the
  torrent is skipped with "episode not found".
- **P2P single-file torrents** keep their shortcut (no analyzer); only the season guard is
  checked there (a lone `S05E07` is refused for 7, `S05E08` for 98). The other single-file
  checks of the debrid rule (absolute markers, numbers without a season, two-episode names)
  aren't applied: in debrid they only run after the analyzer failed to match, and without the
  analyzer's numbering they would refuse files it accepts.

Each rejected file logs one INFO line:
`autoselect > Rejected a file of another season for an absolutely-numbered episode file=… episode=7 expected=S01E07 found=S05E07`
(the file name only, never a link).

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `SEANIME_AUTOSELECT_PROBE_TOP` | `4` | candidates to probe; `0` turns the step off, at most 10 (the extension adds up to 2 while nothing has the first preferred language) |
| `SEANIME_AUTOSELECT_LANGUAGE_WAIT` | `3m` | with "Wait for the release with my language": how long the stream start waits for TorBox before the fallback (Go duration, at most `15m`) |

## Code and tests

`internal/modules/releases/application/trackprobe` (MKV header reader; `codec.go` kinds, `cache.go` versions,
`stats.go` report, run from `main.go` through `host.RunCommand`), `internal/modules/releases/application/autoselect/track_select.go`
(the choice), `internal/modules/releases/application/autoselect/debrid_file_fallback.go` and `season_guard.go` (finding the episode file), `internal/modules/debrid/infrastructure/torbox/cached_link.go` (links to cached files),
`internal/modules/playback/application/debridstream/track_probe.go` (wiring), `internal/modules/releases/application/autoselect/language_hints.go`
(name hints, ranking), `internal/modules/releases/application/autoselect/source_guess.go` (source guess),
`internal/modules/releases/application/autoselect/identity.go` (the same-work check), `identity_franchise.go`
(franchise years from AniList's relations),
`internal/modules/playback/application/debridstream/language_wait.go` (wait limit and fallback).
Tests:

```sh
go test ./internal/modules/releases/application/trackprobe/ ./internal/modules/releases/application/autoselect/ ./internal/modules/debrid/infrastructure/torbox/ ./internal/modules/playback/application/debridstream/
```

`language_hints_test.go` covers the name hints (positives and negatives), the ranking, an
uncached kotopi against a cached VARYG under both settings, a probe overriding a hint, the
per-candidate limit with one slow host, the extension, a lower resolution never winning, and
the production Nia Liston ep 9 candidate list; `client/language_wait_test.go` covers the
wait's stall, limit, success and the fallback's status texts with a fake provider.

`track_parallel_test.go` covers the checks side by side (#70): the production *Nia Liston*
ep 9 case with three slow links (fails when they run one after another), fast candidates
staying one at a time, the limit of 3 at once, stopping the others once Spanish is found, the
time budget's cut-offs in the log, and the source guess and multi-subtitle tie-break.

`identity_franchise_test.go` covers remakes (Hunter x Hunter 2011 vs 1999, Fullmetal Alchemist:
Brotherhood vs 2003, Hellsing Ultimate vs 2001; also end to end with Spanish subtitles on the
old version), franchise years through the prequel chain (Spy x Family S3 with 2022, Bleach TYBW
part 3 with 2004), the year beating a Nyaa source, relations that can't be loaded (error,
timeout, a broken chain) and the cache. `identity_test.go` covers the same-work check: the verdicts of the bug report's real release
names (Yu Yu Hakusho), sources, live-action words, years (One Piece 2023, *Fullmetal Alchemist:
The Sacred Star of Milos* 2011 vs the 2017 film, *Ghost in the Shell* 1995 vs 2017, a later
season named with the franchise year), lengths (24 vs 50 min, ±35 %, unknown, long first and
last episodes) and packs; and, end to end through `FindBestTorrent` with fake TorBox and fake
headers, Yu Yu Hakusho episodes 1 and 3 (with and without a language preference and the
language wait: never the live action), a v2 cache entry read again for its length, One Piece,
movies, the "nothing left" error, the suspicious pack as last resort and a normal show
unchanged.

`debrid_file_fallback_test.go` covers the episode-file rules with synthetic file names (the
production Bleach case, extras, season packs with and without metadata, ambiguous and
mismatching files); `season_guard_test.go` covers the season guard in the debrid and P2P paths
(S05E07 never returned for absolute 7, per-season entries, files without a season, missing or
ambiguous metadata, the log line).

The MKV fixtures are in `internal/modules/releases/application/trackprobe/testdata/` (regenerated by
`make-fixtures.sh`). The codec tests (`codec_test.go`) build synthetic MKV headers in Go (EBML
header, Segment, Tracks, no media): ASS, SRT, PGS, VobSub, mixed, missing `CodecID`, plus the
v1 → v2 cache handling and the report.
