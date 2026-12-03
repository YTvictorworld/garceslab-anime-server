# Subtitle checks that time out (#70)

Date: 2026-12
Files: `internal/torrents/autoselect/track_select.go`, `internal/torrents/autoselect/source_guess.go`, `docs/features/subtitle-autoselect.md`

## 2026-12 (auto-select: subtitle checks that time out, #70)

- **Slow checks side by side** (`internal/torrents/autoselect/track_select.go`): checking a
  TorBox candidate that isn't in the account takes 3-5 s (several API calls before the header
  can be read), so with 3.5 s each, one after another, every candidate could time out and the
  10 s budget was spent without learning anything. Each candidate now has 8 s; when one has
  run for 1 s, the next starts next to it (at most 3 at once); fast ones still run one at a
  time. Link requests stay 500 ms apart across them; once a candidate has the first preferred
  language and those ranked above it are done, the others are cancelled. The 10 s / 15 s
  budgets are unchanged.
- **Source guess** (new `internal/torrents/autoselect/source_guess.go`): a checked candidate
  whose tracks couldn't be read counts by its name's hint, else by its source (CR, DSNP, NF
  WEB releases: Spanish, English, Portuguese, French, German likely), else a multi-subtitle
  name breaks ties among unknowns. Tracks beat a name hint, which beats a source guess.
- **Logs**: the summary and the decision line say why a candidate is unknown (step and time:
  `timed out after 8.0s getting a link from TorBox`, `cut off by the time budget …`), the
  summary counts `cutOff`, each probe line has its `ms`. See `docs/features/subtitle-autoselect.md`;
  tests in `autoselect/track_parallel_test.go`.
