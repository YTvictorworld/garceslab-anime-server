# Docs grouped by topic, a generated docs index and a link check (#96)

Date: 2026-12
Files: `docs/`, `docs/README.md`, `scripts/docs-index.sh`, `scripts/docs-index_test.sh`, `scripts/links-check.sh`, `scripts/links-check_test.sh`, `.github/workflows/ci.yml`, `.gitignore`, `CONTRIBUTING.md`, `AGENTS.md`, `README.md`, `.github/pull_request_template.md`, `modifications/`, `codegen/`, `internal/`, `scripts/`, `seanime-web/src/`

## 2026-12 (docs by topic, #96)

- **Docs in topic folders** (`docs/`): the pages moved, unchanged apart from their links, into
  `getting-started/`, `features/`, `architecture/`, `development/` and `releases/`;
  screenshots stay in `docs/images/`. Every link and `docs/...` path that pointed to the old
  places was updated: in the docs, `README.md`, `CONTRIBUTING.md`, `AGENTS.md`, the
  `modifications/` entries, scripts, workflows and code comments (only comments changed in
  Go and TypeScript code; the comment also reaches `codegen/generated/handlers.json`).
- **Generated docs index** (`scripts/docs-index.sh`, `docs/README.md`): each page starts with
  its title and a one-line `<!-- summary: ... -->`, and the tables of `docs/README.md` are
  generated from them, one per topic folder. CI fails when a table is stale, a page has no
  header or sits outside a topic folder. Seanime had a single hand-written docs list. Tests in
  `scripts/docs-index_test.sh`.
- **Link check** (`scripts/links-check.sh`): CI fails when a relative link, image or
  `src=`/`href=` in any Markdown file of the repository, or a `docs/...md` path named in code,
  scripts or workflows, points to a file that doesn't exist, so moving a page can't break
  links silently. Tests in `scripts/links-check_test.sh`. How to add or move a page:
  `CONTRIBUTING.md` ("Docs pages") and [docs/README.md](../../docs/README.md).
- **Base entry reworded** (`modifications/base-and-branding/2026-11-base-phase-0.md`): it said
  "this file" and "will be listed here as they land" from before `MODIFICATIONS.md` was split
  into one file per change; it now names `MODIFICATIONS.md` and points to the other entries.
