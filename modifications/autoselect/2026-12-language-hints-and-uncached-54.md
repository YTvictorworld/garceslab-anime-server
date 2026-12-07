# Subtitle languages in release names and uncached releases (#54)

Date: 2026-12
Files: `internal/torrents/autoselect/language_hints.go`, `internal/library/anime/autoselect_types.go`, `internal/debrid/client/track_probe.go`, `docs/features/subtitle-autoselect.md`

## 2026-12 (auto-select: subtitle languages in release names and releases that aren't cached yet, #54)

- **Language hints in release names** (new `internal/torrents/autoselect/language_hints.go`;
  `comparison.go`, `autoselect.go`): names such as `(sub. español)`, `[Spanish]`, `VOSE`,
  `es-419` give a subtitle-language hint (multi-subtitle names give none). In a debrid
  auto-select with a language preference, a hinted release moves up the ranking past releases
  without one, never past a better resolution; the cached-first threshold now uses the highest
  score instead of the first candidate's. `trackprobe.LanguageName` names a language for logs.
- **Probing** (`track_select.go`): hinted cached candidates are probed first; each candidate has
  its own 3.5 s limit (was 5 s, which one slow host could stretch to the whole 10 s budget);
  while nothing has the first preferred language, up to 2 more candidates within 15 s in all;
  a candidate that couldn't be probed, and an uncached one, count by their name's hint; real
  tracks override a hint; one summary line per decision.
- **Uncached releases with the preferred language** (`track_select.go`, `autoselect.go`
  `Result.Fallback`/`WaitLanguage`; `internal/library/anime/autoselect_types.go`
  `uncachedLanguage`; `internal/debrid/client/track_probe.go`, `finder.go`, `stream.go`, new
  `language_wait.go`; web `autoselect-profile-form.tsx`, generated `types.ts`): a per-profile
  setting chooses between starting the best cached release (default, with the reason logged)
  and waiting for the uncached one, with a time limit (`SEANIME_AUTOSELECT_LANGUAGE_WAIT`,
  default 3 min), a 45 s stall limit, a "Waiting for TorBox to prepare the Spanish release…"
  status and a fallback to the best cached release. Before, an uncached name-based choice
  waited without a limit and uncached releases were never chosen for their language. See
  `docs/features/subtitle-autoselect.md`; tests in `autoselect/language_hints_test.go` and
  `client/language_wait_test.go`.
