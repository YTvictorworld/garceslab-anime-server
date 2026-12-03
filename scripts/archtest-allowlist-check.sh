#!/usr/bin/env bash
# The inherited exceptions of the architecture test can only shrink (PLAN §7.1, docs/architecture/archtest.md):
# fails if internal/archtest/legacy_allowlist.txt has an entry that the base branch's copy
# doesn't have. Comments, blank lines and spacing don't count; removed entries are welcome.
#
# Usage: scripts/archtest-allowlist-check.sh <base>    (a commit or tree, e.g. origin/main)
# CI runs it on pull requests with the base branch (FETCH_HEAD). Exit codes: 0 fine, 1 new
# entries, 2 usage error.
set -euo pipefail

root="${ARCHTEST_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}"
list=internal/archtest/legacy_allowlist.txt
cd "$root"

if [ "$#" -ne 1 ]; then
    echo "usage: $0 <base commit or tree>" >&2
    exit 2
fi
base="$1"
if ! git rev-parse --verify --quiet "$base^{tree}" >/dev/null; then
    echo "::error::archtest-allowlist-check: unknown base '$base'" >&2
    exit 2
fi
if [ ! -f "$list" ]; then
    echo "::error::archtest-allowlist-check: $list is missing" >&2
    exit 2
fi

# entries: the list without comments and blank lines, one space between fields, sorted.
entries() {
    sed -e '/^[[:space:]]*#/d' -e 's/[[:space:]][[:space:]]*/ /g' -e 's/^ //' -e 's/ $//' | grep -v '^$' | LC_ALL=C sort -u || true
}

if ! git cat-file -e "$base^{tree}:$list" 2>/dev/null; then
    echo "==> the base has no $list yet: nothing to compare"
    exit 0
fi

old=$(git show "$base^{tree}:$list" | entries)
new=$(entries <"$list")
added=$(LC_ALL=C comm -13 <(printf '%s\n' "$old") <(printf '%s\n' "$new") | grep -v '^$' || true)
removed=$(LC_ALL=C comm -23 <(printf '%s\n' "$old") <(printf '%s\n' "$new") | grep -v '^$' || true)

if [ -n "$added" ]; then
    echo "::error::$list only shrinks, but this change adds:" >&2
    printf '%s\n' "$added" | sed 's/^/    /' >&2
    echo "New code must follow the rules instead (see docs/architecture/archtest.md). Code that moves keeps no exception: fix it while moving it." >&2
    exit 1
fi
count() { if [ -z "$1" ]; then echo 0; else printf '%s\n' "$1" | wc -l | tr -d ' '; fi; }
echo "==> $list: no new entries ($(count "$removed") removed, $(count "$new") left)"
