# Refactor rules for contributors and AI agents, self-review, no line limit (#103)

Date: 2026-12
Files: `CONTRIBUTING.md`, `AGENTS.md`, `.github/pull_request_template.md`, `.github/scripts/pr-ready.sh`, `.github/scripts/pr-ready_test.sh`, `.github/workflows/pr-ready.yml`, `internal/archtest/`, `docs/architecture/overview.md`, `docs/architecture/archtest.md`, `docs/README.md`

## 2026-12 (refactor rules, #103)

- **Refactor rules** (`CONTRIBUTING.md`, `AGENTS.md`): where code goes (one module per feature in
  `internal/modules/<module>/` with `contracts`, `domain`, `application`, `infrastructure` and
  `webapi`), the dependency rule (a module uses another only through its `contracts`, checked by
  the architecture test), refactor pull requests change no behaviour, the style guideline "a file
  does one thing; if it does several, split it", and how an unused feature is parked. Seanime had
  none of these. See [docs/architecture/overview.md](../../docs/architecture/overview.md), a short
  version of the refactor plan: target layout, dependency rule, order of the steps, parking, and
  what is parked and what isn't.
- **Self-review before pushing** (`CONTRIBUTING.md`, `AGENTS.md`,
  `.github/pull_request_template.md`, `.github/scripts/pr-ready.sh`): before pushing, review your
  own diff, reproduce each suspected bug, fix the real ones with a regression test and say which
  were dismissed and why. The PR template has a "Self-review" section and a "Self-review done"
  box; the PR ready check fails when the box is unticked or missing, or the section is missing or
  left as the template has it. Tests in `.github/scripts/pr-ready_test.sh`.
- **No line limit** (`internal/archtest/`, `docs/architecture/archtest.md`): the `file-size` rule
  of the architecture test (at most 800 lines per file in `internal/modules`, a warning from 500)
  is removed; the style guideline replaces it. A test locks that a long file breaks no rule.
