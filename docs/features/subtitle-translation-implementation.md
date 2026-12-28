# Automatic subtitle translation: implementation plan
<!-- summary: How the subtitle translation plan (with its six addenda) maps onto the module architecture: the subtranslate module, its database, the events from playback and library, "prepare the next episode" (#76), the steps and their tests -->

This is the plan for building automatic Spanish subtitles translated on your own server, the
first feature after the refactor (refactor plan §8.8, row S-11). The feature plan itself is the
maintainer's (`subtitle-translation-plan/PLAN.md`, outside the repository); its addenda override
the earlier sections, and **Addendum 3 holds the maintainer's answers**. This page maps that plan
onto the code as it is today (modules under `internal/modules/<m>/`, `internal/host` as the
composition root, one versioned schema per module, no package-level variables in modules) and
lists the steps of the single pull request, one commit each.

## What the user gets

- An episode whose file has no Spanish subtitles gets a track "Español latino (traducción
  automática)", made on the server by a local language model from the best text track of the
  file (English first, then French, …). It appears in the subtitle list with its percentage
  while it is being made, and the part around where you are watching is translated first.
- Nothing leaves the server: no external translation service, no uploads. The language model is
  a separate container with the GPU (`llama-server` behind `llama-swap`, any OpenAI-compatible
  server works); the server only talks to it on the internal network.
- If the file already has a complete Spanish track, nothing is translated (the maintainer's rule).
- A translation that has started always finishes, even if nobody keeps watching; translations
  are never deleted automatically.
- While you watch episode N, the server prepares episode N+1 once (one release search at 50 %),
  and if that file has no Spanish, translates it ahead; pressing Next uses that same release
  (#76). If N+1 has not aired yet, it waits in the airing queue and is translated when a release
  appears (Addendum 5).
- A Spanish track whose timing is off against another track of the same file can be corrected
  ("Español (sincronizado)", Addendum 4).

## The maintainer's answers that shape the code (Addendum 3)

| Question | Answer | In the code |
|---|---|---|
| Variant | `es-419` by default | `Settings.DefaultTarget = "es-419"`; per profile `translationTarget` |
| Honorifics | keep | `translate.HonorificsKeep` default |
| Openings and endings | never translated | `domain.Translatable` copies songs and karaoke |
| Gaps | the original line in italics, semi-transparent (A3.4) | `domain.GapLine`, profile `translationGapFallback = "source"` |
| Wait before starting | 5–10 s, only without Spanish | server setting `MaxWaitSeconds` (default 10) returned to the TV; the TV waits (TV PR) |
| Model | quality without format errors first, then speed; a 4B model fully on the GPU; "calidad" optional | presets `equilibrado` (default) and `calidad`; one model per job |
| Licences | personal, non-commercial; Apache-2.0 for the documented default | docs use Qwen3-4B-Instruct-2507 IQ4_XS (Q4_K_M as fallback) |
| Prepare ahead | yes, the next episode of what each profile watches | `playback/application/preparenext` (Addendum 6) |
| Per profile | "translate automatically", on by default (A3.2) | profile player prefs `autoTranslateSubtitles` |

## Where the code goes

```
internal/modules/subtranslate/
  module.go                 wiring: New(deps), Routes, Start/Stop (worker, health check, airing ticker)
  contracts/                what playback, host and the API use: Service (status, enqueue, position),
                            the generated track, the API types, the websocket event names
  domain/                   rules, no I/O
    ass/ srt/ markers/ lang/  lossless ASS/SRT, tag placeholders, language registry (from PR #34)
    translate/              prompt, presets, model hints, line validation
    timing/                 timing measurement and alignment (sync, reuse across releases)
    decide.go               the Spanish rule and the source track choice (§4.1)
    planner.go              which chunk next (W0, 180 s ahead, 600 s cushion, gaps; A3.6, A3.11)
    job.go                  keys, statuses, priorities and ranks, progress, labels
    output.go               line breaking, gap lines, the output header and file
    glossary.go             entries, what goes into a prompt, the memory from translated lines
    retention.go            what to delete (off by default; ≥ 90 days; size cap, least used first)
    airingwatch.go          the airing queue's states and retry schedule (Addendum 5)
  application/
    ports.go                LLM, Store, Files, Extractor, Tracks, Linker, Catalog, Prefs, Events, Clock
    translate_lines.go      a chunk through the model: batches, context, validation, the retry ladder
    service.go              status, enqueue (decide → job), position, cancel, retry, delete
    worker.go               one scheduler, up to N slots; preemption between chunks; resume after restart
    airing.go               the airing queue: register, check, cancel
    sync.go                 the timing correction job
  infrastructure/
    sqlite/                 subtranslate.db: subtitle_jobs, subtitle_job_requests, subtitle_glossary,
                            subtitle_tm, airing_watch (versioned migrations, module "subtranslate")
    files/                  <data>/subtranslate/results/…: source lines, parts.jsonl, final .ass/.srt
    llm/                    the OpenAI-compatible client and a fake model (tests, local development)
    extract/                Matroska subtitle extraction by Cues over Range requests, paced, with a
                            scan fallback (port of the TV's extractor)
  webapi/                   /api/v1/subtranslate/… (profile required)
  tools/fakellm/            a fake OpenAI-compatible server for local development
```

Other modules (each only through contracts, as archtest requires):

- **playback** publishes two events on the server's event bus in `playback/contracts`:
  `playback.stream-resolving` (the translation no longer warms the model up on it, #376 review:
  it loads the model only when the file's state says a job is about to need it, queued or reading
  its lines, so a translated file or one with Spanish never takes GPU memory from the video
  converter) and `playback.stream-ready` (provider, info hash,
  file id and path, media, episode, client and profile; never the link). The debrid stream start
  fires them where it already notifies the direct stream observer. The `external-player-open-url`
  payload gains `subtitleTranslation` through a port the host fills from the subtranslate
  contract.
- **playback** gets the use case of #76 and Addendum 6, `application/preparenext`: at 50 % one
  release choice for N+1 (the auto-select with the profile's rules, no stream), stored per profile;
  added to the debrid account at ~85 %, cached or not (a refusal for lack of room skips it
  quietly); on Next the stored choice
  is used and only the link is asked for. Discarded when the anime, the profile or the language
  settings change, or after an hour. It publishes `playback.next-episode-prepared` (the chosen file)
  and `playback.next-episode-not-aired` (for the airing queue).
- **library** publishes `library.episode-progress` from the continuity update the TV sends every
  15 s (profile, media, episode, position, duration): the trigger of 50 %/85 %, of the airing
  queue and of the viewers' positions.
- **profiles**: the player prefs gain `autoTranslateSubtitles`, `translationTarget`,
  `translationPreset`, `translationGapFallback` and `autoSyncSubtitles` (all optional; nil = default).
- **releases**: subtranslate reads the track list through a port the host fills (the same track
  probe cache, key re-implemented as `domain.FileRef`).

### Conflicts between the plan and the code, and the choice made

1. **"Track.Number, UID and Default in the track probe"** (§1/§2.2): the probe's `Track` has
   `Number` and `CodecID` (cache v3) but no `UID` and no default flag. Instead of changing the
   releases module's cache format, the subtranslate extractor reads the header itself (it needs
   `CodecPrivate` anyway, the ASS header) and gets UID and default there. The probe cache is used
   for the fast "has Spanish?" answer.
2. **A separate `subtranslate.db`** (§2.4): kept, with the module's own versioned schema through
   `sqlitex.Migrate` (module `subtranslate`), like profiles.db's modules. Existing files are not
   touched.
3. **Hooks in `core`** (§2.2): replaced by bus events published by playback and library, as the
   refactor plan's pilot section says; nothing new imports `core`.
4. **Priorities** (§2.4 "0 watching, 1 manual, 2 prefetch") are replaced by Addendum 2's four
   classes (watching, finish, manual, prefetch) and Addendum 3's ranking across jobs (urgent,
   ahead, cushion, gaps of watched jobs, then finish, manual, prefetch).
5. **Retention** (§2.5 90 days/2 GB, §6bis 30 days) is replaced by Addendum 2: never by default.
6. **Prefetch at 5 minutes** (§6.1) is replaced by Addendum 6's single "prepare next episode" at
   50 %, which lives in playback (the maintainer's decision), not in subtranslate.
7. **Model download from the web** (§10.5, A3.10): this PR shows the models the LLM server
   announces and lets you pick one per preset; downloading GGUF files is left out (it needs the
   shared model volume and a decision about where downloads run, see the questions in the PR).
8. **Glossary seeding from AniList characters**: the catalog contract has no characters; the
   adapter uses the platform (`GetAnimeDetails`) through a port the host fills.

## Steps (one commit each)

| # | Step | Tests |
|---|---|---|
| 0 | This plan | — |
| 1 | Domain core from PR #34 moved into the module (ASS/SRT lossless, placeholders, languages, prompt, presets, validation) without package-level variables; decision, planner, jobs and priorities | golden ASS round-trip, tokenizer, classifier, decision cases of §12.1, planner (A3.5 seek example, slots, viewers) |
| 2 | Output (line breaking 42×2, gap line, header and title, ASS/SRT writer from lines), glossary, retention, airing schedule | tables per rule, fake dates |
| 3 | Timing: measure and align a track against another (Addendum 4) and find the offset between two releases (A3.12) | constant +1.5 s, irregular, split line, cut scene, already correct |
| 4 | LLM: port, OpenAI-compatible client (JSON schema, line mode, health, models), fake model and `tools/fakellm`; translating a chunk with context and the retry ladder (temperature 0.4 → halves → line by line → without inner tags → source line) | fake model with scripted faults: broken tags, broken JSON, wrong count, loops |
| 5 | Extraction by Cues over Range (W0 first, paced, 429/503 with Retry-After, fresh link on 403/410), scan fallback | synthetic MKV written in the test, fake HTTP server with Range and 429 |
| 6 | Storage: subtranslate.db (versioned migrations, table owners) and the result files (parts, final file, source lines) | new file, reopen, migrate twice, restart resumes |
| 7 | The service and the worker: enqueue, dedupe, priorities, chunks while watching, preemption, resume after restart, finish without viewers, translation memory, retention, health/offline | fake clock, fake LLM, fake extractor; race detector |
| 8 | Airing queue (Addendum 5) and the sync job (Addendum 4) | fake clock and catalog |
| 9 | HTTP API and websocket events, codegen | handler tests: 409 has Spanish, 422 no source, /lines?since, events only to the asking device |
| 10 | Wiring: host, playback events, library progress event, profile prefs, the payload field | wiring and characterization tests |
| 11 | Prepare the next episode (#76, Addendum 6) in playback | fake clock: 50 %, 85 %, cached/uncached, discard rules, not aired → airing queue |
| 12 | Web: Settings → Translation tab, jobs list, glossary, profile fields | `npm test`, build |
| 13 | Docs: feature page, self-hosting (the GPU container), modifications | links and index checks |

## Running it on the server (summary; details in the feature page)

1. The GPU on NixOS (`nvidia-gpu.nix`, rebuild and reboot) and the `llm` service in the compose
   project (llama-swap with CUDA, no published ports).
2. A model file in the `llm_models` volume (the maintainer downloads and approves it), and its name
   in llama-swap's config as `equilibrado`.
3. In the web: Settings → Translation → enable, URL `http://garceslab-llm:8080/v1`, "Test
   connection".
