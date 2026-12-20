# Modifications, one file per change

Garceslab Anime is a modified version of Seanime (GPL-3.0). Section 5a of the license asks for a
prominent notice of what was changed and when. That notice is
[MODIFICATIONS.md](../MODIFICATIONS.md) together with this folder: every change compared with
Seanime v3.10.5 has its own file here, in a folder per topic, and MODIFICATIONS.md lists them all.

## Where a change goes

```
modifications/<topic>/<YYYY-MM>-<slug>.md
```

| Topic folder | What goes there |
|---|---|
| `architecture/` | The refactor into modules: startup (`internal/host`), shared technical packages, code moved into `internal/modules` |
| `autoselect/` | Choosing the release and the file to play: subtitle languages, track probe, seasons, live action |
| `base-and-branding/` | The fork's base: branding, links, the disabled updater, project files |
| `catalog/` | Finding anime: search suggestions, episode tags, custom sources |
| `ci-and-releases/` | Documentation, contribution rules, CI, versions and the release workflow |
| `concurrency/` | Data races and other concurrency fixes |
| `dependencies/` | Dependency updates that needed code changes |
| `playback-and-debrid/` | Starting and running playback, debrid services (TorBox) |
| `privacy/` | What the server logs or shares |
| `settings/` | Saving and loading the app settings |
| `profiles/` | Local profiles, viewer sessions, per-profile settings, plugins acting for a profile |
| `tv-updates/` | The proxy to the TV app updater |

A new topic is fine when none of these fits: create the folder (a-z, 0-9 and hyphens).

## Naming rules

- One file per change (usually one pull request).
- File name: `<YYYY-MM>-<slug>.md`, the month the change landed, then a short English slug in
  lower case with hyphens. End the slug with the issue or PR number when there is one:
  `2026-12-torbox-not-listed-yet-85.md`.
- The file sits directly in a topic folder; no deeper folders, no entries next to this README.

## Template

```markdown
# <What changed, in a few words> (#N)

Date: YYYY-MM
Files: `internal/<package>/<file>.go`, `docs/<topic>/<page>.md`

## YYYY-MM (<short heading>, #N)

- **<What changed>** (`internal/<package>/<file>.go`): what Seanime did before, what it does
  now, and why. Name the tests and the doc. See `docs/<topic>/<page>.md`; tests in
  `<file>_test.go`.
```

- The first line is the title. Leave out ` (#N)` when there is no issue or PR number.
- `Date:` is the month of the change and must match the file name.
- `Files:` lists the code paths the change touches (folders are fine for a whole package).
- Everything from the `## ` heading down is the description. Links are relative to this file,
  so a doc is `../../docs/<topic>/<page>.md`.

## Regenerating the index

The list in MODIFICATIONS.md is generated; don't edit it by hand. After adding, renaming or
retitling a file:

```sh
scripts/modifications-index.sh           # rewrites the list in MODIFICATIONS.md
scripts/modifications-index.sh --check   # what CI runs: fails if the list is stale
```

`--check` also fails when a file has no `Date:` or `Files:` line, when the date doesn't match the
file name, or when a file isn't in a topic folder. Commit the new file and MODIFICATIONS.md
together. The script's own tests: `bash scripts/modifications-index_test.sh`.
