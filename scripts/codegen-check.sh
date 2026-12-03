#!/usr/bin/env bash
# Stable codegen: runs codegen (codegen/main.go) and fails if that changes any file, i.e. if the
# generated files committed in git (the web's and the TV's API types, codegen/generated/*.json,
# internal/events/endpoints.go, ...) are not what the Go code produces. See docs/development/codegen.md.
#
# Usage: scripts/codegen-check.sh      (needs Go and git; no network once modules are cached)
#
# It compares the whole working tree before and after codegen, so it also catches files codegen
# starts writing in the future. When it fails, the tree is left with the regenerated files:
# review them and commit them.
set -euo pipefail

cd "$(dirname "$0")/.."

tree_state() {
    git status --porcelain=v1 --untracked-files=all
    git diff HEAD --no-ext-diff --binary
}

before=$(tree_state | git hash-object --stdin)
status_before=$(git status --short --untracked-files=all)

echo "==> codegen (cd codegen && go run main.go)"
(cd codegen && go run main.go >/dev/null)

after=$(tree_state | git hash-object --stdin)

if [ "$before" != "$after" ]; then
    echo "::error::codegen changed files: the committed generated files are out of date." >&2
    echo "Run 'cd codegen && go run main.go' and commit the result (see docs/development/codegen.md)." >&2
    # In CI the tree starts clean, so "after" lists what codegen changed. Locally, a file edited
    # by hand that codegen put back shows up only in "before".
    echo "Changed files before codegen:" >&2
    echo "${status_before:-  (none)}" >&2
    echo "Changed files after codegen:" >&2
    git status --short --untracked-files=all >&2
    git --no-pager diff --stat >&2
    # The first lines of the diff (head may cut git off; that's fine).
    { git --no-pager diff | head -n 200 >&2; } || true
    exit 1
fi

echo "==> generated files are up to date"
