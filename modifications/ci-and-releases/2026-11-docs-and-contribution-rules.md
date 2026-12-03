# Documentation and contribution rules

Date: 2026-11
Files: `README.md`, `docs/`, `docs/README.md`, `docs/images/`, `CONTRIBUTING.md`, `AGENTS.md`, `.github/`, `scripts/check.sh`, `.github/workflows/pr-ready.yml`, `.github/scripts/pr-ready.sh`

## 2026-11 (documentation and contribution rules)

- **Docs:** a feature overview with screenshots in `README.md`; `docs/` is the home of all
  documentation (`docs/README.md` index, new `profiles.md`, `configuration.md`,
  `subtitle-autoselect.md`, `title-search.md`, `episode-tags.md`; `self-hosting-webos.md` and
  `phase2-direct-play.md` updated); screenshots in `docs/images/` (WebP, made-up profiles).
- **Contribution rules:** `CONTRIBUTING.md` (issue first, tests with regression tests and docs
  in every PR, the "(WIP)" rule), a new `AGENTS.md`, the pull request checklist and issue
  templates (`.github/`), `scripts/check.sh` (the Go checks CI runs) and the
  `PR ready (WIP rule)` workflow (`.github/workflows/pr-ready.yml`,
  `.github/scripts/pr-ready.sh` with its tests). The existing CI workflows are unchanged.
