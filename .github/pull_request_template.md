<!--
Title: start it with "(WIP)" and keep the PR as a draft until EVERY box below is ticked and
CI is green. The "PR ready (WIP rule)" check enforces this (see CONTRIBUTING.md).
After "(WIP)", the title is a Conventional Commit, e.g. "fix(scope): what it fixes": PRs are
squash-merged and the title becomes the commit on main. Write what people using the app notice,
in everyday words ("perf(player): episodes start playing faster"), not how it's implemented.
For a box that doesn't apply, write "n/a" next to it and tick it.
-->

Closes #
<!-- Closes #N — for partial work, link a sub-issue (`Closes #<sub-issue>`, see CONTRIBUTING.md). -->

## Summary

What does this change, and why?

## How it was tested

Commands you ran, and what you checked by hand.

## Self-review

<!-- Before pushing, review your own diff and reproduce every suspected bug (see "Self-review before you push" in CONTRIBUTING.md). "Nothing found" is a valid answer. -->

- **Found:**
- **Reproduced and fixed:**
- **Dismissed, and why:**

## Screenshots (UI changes)

| Before | After |
|---|---|
| | |

## Checklist

- [ ] Linked issue: `Closes #N` above.
- [ ] PR title is a Conventional Commit (`type(scope): description`, imperative, English); it becomes the squash commit on `main`. The description says what people using the app notice, in everyday words: no function, file or module names, no jargon (see "Titles people understand" in CONTRIBUTING.md).
- [ ] Tests added or updated: a regression test that fails before a bug fix and passes after it, or tests that lock a new feature's behaviour.
- [ ] Go: `scripts/check.sh` passes (`go build ./...`, `go vet`, `go test` on the touched packages and the whole regression suite).
- [ ] Web (if `seanime-web` changed): `npm test` and `npm run build` pass.
- [ ] UI changes: BEFORE and AFTER screenshots attached (TV at 1920×1080), and saved in `docs/images/` if they document a feature.
- [ ] Docs updated in `./docs` (a new page: its two-line header and `scripts/docs-index.sh` run; see "Docs pages" in CONTRIBUTING.md).
- [ ] No secrets or private data (IPs, server URLs, tokens, emails, real names) in code, commits or screenshots.
- [ ] Changes to code that comes from Seanime: a new file in `modifications/<topic>/` and `scripts/modifications-index.sh` run (see `modifications/README.md`).
- [ ] Self-review done (see the Self-review section).
