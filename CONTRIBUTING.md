# Contributing to Garceslab Anime

Thanks for helping! Garceslab Anime is a small, self-hosted project derived from Seanime
(GPL-3.0). Contributions of any size are welcome, and **AI-assisted contributions are welcome
too**: there are no special rules about using AI tools, the same checks apply to every change.
AI coding agents: read [AGENTS.md](AGENTS.md).

The TV app has its own repository and guide:
[garceslab-anime-tv](https://github.com/YTvictorworld/garceslab-anime-tv/blob/main/CONTRIBUTING.md).

## The rules in short

1. **Every change starts with an Issue.** Describe the bug or the idea first
   ([bug report](https://github.com/YTvictorworld/garceslab-anime-server/issues/new?template=bug_report.yml),
   [feature request](https://github.com/YTvictorworld/garceslab-anime-server/issues/new?template=feature_request.yml)).
2. **Then open a Pull Request that references it** with `Closes #N` (or `Fixes #N`,
   `Resolves #N`) in the description.

   If your change covers only part of an issue, don't write `Part of #N` (the PR ready check
   doesn't accept it, and `Closes #N` would close the whole issue too early). Use a
   **sub-issue**: create one under the parent issue for exactly your scope (GitHub → the parent
   issue → Sub-issues → Create sub-issue, or ask a maintainer), and write `Closes #<sub-issue>`
   in the PR. The parent issue closes when all its sub-issues are done.
3. **Every PR adds or updates tests**, including **regression tests**:
   - a **bug fix** includes a test that **fails before the fix and passes after** it;
   - a **feature** includes tests that **lock its behaviour**.
4. **Every PR documents what it changes in [`./docs`](docs/README.md)**: a new doc or an update
   to an existing one. A new page gets a two-line header, and the [docs index](docs/README.md)
   is generated from it ([Docs pages](#docs-pages)).
5. **A PR is "ready" only when every check below passes.** If even one is failing or missing,
   the title starts with **`(WIP)`** and the PR stays a **draft**.
6. **The PR title is a Conventional Commit** (`type(scope): description`). PRs are
   **squash-merged**, and the title becomes the commit on `main` ([Merging](#merging-squash-only)).
   Its description says, in everyday words, what people using the app notice
   ([Titles people understand](#titles-people-understand)).

## When a PR is ready

The [pull request template](.github/pull_request_template.md) has this checklist. Tick every
box; for one that doesn't apply (e.g. screenshots for a change without UI), write "n/a" next to
it and tick it.

- [ ] **Linked issue:** `Closes #N` in the description.
- [ ] **PR title** is a Conventional Commit (`type(scope): description`); it becomes the
      squash commit on `main` (see [Merging](#merging-squash-only)). The description says
      what people using the app notice, in everyday words, with no code names or jargon
      ([Titles people understand](#titles-people-understand)).
- [ ] **Tests:** added or updated, with a regression test for a bug fix and tests that lock the
      behaviour of a feature.
- [ ] **Go checks pass** (see [Running the checks](#running-the-checks)): `go build ./...`,
      `go vet` on the touched packages, `go test` on the touched packages **and** the whole
      regression suite.
- [ ] **Web checks pass** if `seanime-web` changed: `npm run build` (includes the typecheck) and
      `npm test` in `seanime-web/`.
- [ ] **UI changes:** BEFORE and AFTER screenshots attached to the PR (1920×1080 for the TV,
      the usual desktop size for the web), and saved under `docs/images/` when they document a
      feature. Screenshots contain **no private data** (see below).
- [ ] **Docs** updated in `./docs`.
- [ ] **No secrets or private data** (IP addresses, server URLs, tokens, passwords, emails,
      real names) in code, commits or images.
- [ ] Changes to code that comes from Seanime: a new file in `modifications/<topic>/` and
      `scripts/modifications-index.sh` run (see [modifications/README.md](modifications/README.md)).

### The "(WIP)" check

The **PR ready (WIP rule)** workflow ([`.github/workflows/pr-ready.yml`](.github/workflows/pr-ready.yml))
runs on every PR and every edit of its title or description. If the title does **not** start
with `(WIP)` and any of these is true, it fails and labels the PR `wip`:

- no linked issue in the description (`Closes|Fixes|Resolves #N`);
- the title is not a Conventional Commit (`type(scope): description`, see
  [Merging](#merging-squash-only)), or has `(WIP)` anywhere but at the start;
- a checklist box is not ticked;
- a required CI job (Go, Web, Secrets, Docker image) failed or hasn't finished.

With a `(WIP)` title it passes and lists what is still missing. When everything is green,
remove `(WIP)` and mark the PR ready for review. The rule itself is in
[`.github/scripts/pr-ready.sh`](.github/scripts/pr-ready.sh), with tests in
`pr-ready_test.sh` (`bash .github/scripts/pr-ready_test.sh`).

## Running the checks

### Go (server)

[`scripts/check.sh`](scripts/check.sh) runs exactly what CI runs: `go build ./...`, `go vet` and
`go test`, skipping only the tests in
[`.github/scripts/known-failing-go-tests.txt`](.github/scripts/known-failing-go-tests.txt)
(they already fail on a clean Seanime v3.10.5 checkout, e.g. `TestUsesPrivilegedCommandSettings`,
and stay listed as known until fixed). With Go installed:

```sh
scripts/check.sh                                         # the whole regression suite
scripts/check.sh ./internal/profiles/... ./internal/handlers/   # vet + test the touched packages
CHECK_RACE=1 scripts/check.sh ./internal/handlers/              # also with the race detector
```

CI also runs every test with the race detector (`go test -race`, the **Go (race detector)** job);
see [docs/development/testing.md](docs/development/testing.md#race-detector-in-ci).

Without Go, run it in the official image (Go 1.27.1, the version in `go.mod`):

```sh
mkdir -p ~/.cache/garceslab-go
docker run --rm --dns 1.1.1.1 -u "$(id -u):$(id -g)" -e HOME=/tmp \
  -e GOCACHE=/tmp/go/cache -e GOMODCACHE=/tmp/go/mod \
  -v "$PWD:/src" -v "$HOME/.cache/garceslab-go:/tmp/go" -w /src \
  golang:1.27.1 scripts/check.sh
```

Run the whole suite before marking a PR ready, even if you only touched one package.

### Web interface

```sh
cd seanime-web
npm ci
npm test          # vitest
npm run build     # typecheck + production build
```

### Image and end-to-end

- Docker image: `docker build -t garceslab-anime-server .`
- Viewer sessions end to end (throwaway server, no real debrid account): see
  [docs/features/phase2-direct-play.md](docs/features/phase2-direct-play.md#tests).
- From source with the web UI: [DEVELOPMENT_AND_BUILD.md](DEVELOPMENT_AND_BUILD.md) (build
  `seanime-web`, copy `seanime-web/out` to `web/`, then `go build`).
- API types for the web UI and the TV app are generated from the Go handlers (`codegen/`). Run it
  after changing a handler or a type it returns, and commit the result: CI fails when the
  committed files are out of date (`scripts/codegen-check.sh`, see
  [docs/development/codegen.md](docs/development/codegen.md)).
- The architecture test (`internal/archtest`, part of `go test ./...`) fails when code breaks the
  module rules: layers inside `internal/modules`, modules talking only through `contracts`, GORM
  only in `infrastructure`, nothing new on `internal/core`. Its list of inherited exceptions only
  shrinks; see [docs/architecture/archtest.md](docs/architecture/archtest.md).

## Docs pages

Pages live in topic folders, `docs/<topic>/<page>.md` (for example `docs/features/profiles.md`),
with English file names in lower case with hyphens; screenshots go in `docs/images/`. Each page
starts with a two-line header, the title and a one-line summary:

```markdown
# Episode tags: CANON / FILLER / RECAP / MIX
<!-- summary: CANON / FILLER / RECAP / MIX episode tags from MyAnimeList data, providers and caching -->
```

The tables in [docs/README.md](docs/README.md) are generated from these headers, one per topic
folder; don't edit them by hand. After adding, moving or retitling a page:

```sh
scripts/docs-index.sh           # rewrites the tables in docs/README.md
scripts/docs-index.sh --check   # what CI runs: fails if a table is stale or a header is missing
scripts/links-check.sh          # what CI runs: fails on a link or docs/ path that points nowhere
```

`links-check.sh` checks every Markdown file of the repository (links, images, `src=`/`href=`)
and every `docs/...md` path named in code, scripts and workflows, so a moved page fails CI until
each link to it is fixed. The scripts' own tests: `bash scripts/docs-index_test.sh` and
`bash scripts/links-check_test.sh`.

## Screenshots

- Use a **throwaway local server** with made-up profiles (Alex, Sam, Kids, …), never your own
  server or a production one.
- Check every image before you commit it: no real names, IP addresses, server URLs, emails,
  tokens, time zones or file paths with user names. Anime covers and banners from AniList are
  fine; don't add fan art.
- Save them as WebP (or compressed PNG), at most about 1600 px wide, without metadata, e.g.
  `magick shot.png -strip -resize '1600x1600>' -quality 78 docs/images/shot.webp`.

## Commits and branches

- Branch from `main`: `feature/<name>`, `fix/<name>` or `docs/<name>`.
- Commits inside a pull request can be anything: small, messy, "WIP". Only the **PR title**
  ends up on `main` (see [Merging](#merging-squash-only)). Explain the why in the PR
  description; it stays linked from the commit on `main`.
- Never commit secrets, `config.toml`, databases (`*.db`), logs or fixtures with real user data.
  CI runs gitleaks on the whole history.

## Merging (squash only)

Pull requests are merged with **squash merge** only; merge commits and rebase merges are
disabled in the repository settings. When a PR is merged:

- its commits become **one commit on `main`**: one PR = one commit;
- that commit's **title is the PR title**, with ` (#N)` appended by GitHub, and its body is the
  list of the PR's commit messages;
- the PR's branch is **deleted automatically**;
- `Closes #N` in the PR description still closes the issue.

So **the PR title must be a [Conventional Commit](https://www.conventionalcommits.org/)**, in
English, in the imperative, and without `(WIP)` by the time it is merged (a PR whose title
starts with `(WIP)` isn't ready, and `(WIP)` anywhere else in the title fails the check):

```
type(scope): description
```

- `type` is one of `feat`, `fix`, `docs`, `test`, `ci`, `build`, `chore`, `refactor`, `perf`,
  `style`, `revert`, `deps`; add `!` before the `:` for a breaking change (`feat(api)!: …`).
- `(scope)` is optional: the area it touches, e.g. `fix(directstream): …`.
- Examples: `feat(profiles): add a PIN to profiles`, `docs: explain the squash-merge policy`.
  Dependabot's titles (`chore(deps): bump …`, `build(deps-dev): bump …`) already fit.

The *PR ready (WIP rule)* check fails when the title doesn't have this form, and lists it as
still missing while the title starts with `(WIP)`.

Because only the title reaches `main`, the commits inside the PR can be small or messy. To bring
in changes from `main` or to fix a conflict, **merging `main` into your branch is fine**: there
is no need to rebase or force-push.

### Titles people understand

The title is also what people read to know what changed: in the history of `main`, in the
release notes and, for the TV app (same rule in its repository), in the TV's "new version"
banner.
So the description says **what the person using the app notices**, not how it is
implemented:

- Use everyday words. It must make sense without reading the code or the issue.
- No function, file or module names, and no internal jargon ("completion saves", "cluster
  header", "paced reads", "lane", "RTD3", ...).
- `ci`, `test`, `build`, `refactor` and `docs` PRs use plain words too.
- The PR description can be as technical as needed; the title is the short summary.

Examples (hard to understand → clear):

- `fix(player): retry failed episode completion saves until the server confirms them`
  → `fix(player): finished episodes are always marked as watched, even if saving fails the first time`
- `perf(player): start direct play without waiting on paced header, subtitle and font reads`
  → `perf(player): episodes start playing faster`
- `fix(autoselect): rank preferred subtitle languages and count only text tracks`
  → `fix(autoselect): prefer releases that really have subtitles in your language`

The *PR ready* check only checks the format; whether the title is clear is up to you and the
reviewer.

## License and notices

Garceslab Anime is derived from Seanime (© 5rahim and contributors) and is not our property.
Keep every existing copyright and license notice. Code that comes from Seanime and is changed in
a meaningful way gets an entry (GPL-3.0 section 5a): a new file in `modifications/<topic>/`, listed
in [MODIFICATIONS.md](MODIFICATIONS.md) by `scripts/modifications-index.sh`. The template and the
naming rules are in [modifications/README.md](modifications/README.md).
By contributing you agree that your contribution is licensed under the GPL-3.0, like the rest
of the project.

Please don't report Garceslab Anime issues to Seanime or Seanime Tenji.
