#!/usr/bin/env bash
# Tests for archtest-allowlist-check.sh. Run: bash scripts/archtest-allowlist-check_test.sh
set -uo pipefail

script="$(cd "$(dirname "$0")" && pwd)/archtest-allowlist-check.sh"
failures=0
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
list=internal/archtest/legacy_allowlist.txt

# setup <name>: a git repository whose index (the "base", as a tree) has a list of two entries.
setup() {
    root="$work/$1"
    mkdir -p "$root/internal/archtest"
    git -C "$root" init -q
    printf '# header\n\ncore internal/a internal/core\ngorm internal/b gorm.io/gorm\n' >"$root/$list"
    git -C "$root" add "$list"
    base=$(git -C "$root" write-tree)
}

# expect <wanted exit> <description> <wanted text or ""> <args...>
expect() {
    local want="$1" what="$2" text="$3" out code
    shift 3
    out=$(ARCHTEST_ROOT="$root" bash "$script" "$@" 2>&1)
    code=$?
    if [ "$code" -ne "$want" ]; then
        echo "FAIL: $what (exit $code, wanted $want)"
        echo "$out" | sed 's/^/    /'
        failures=$((failures + 1))
    elif [ -n "$text" ] && ! grep -Fq -- "$text" <<<"$out"; then
        echo "FAIL: $what (output lacks \"$text\")"
        echo "$out" | sed 's/^/    /'
        failures=$((failures + 1))
    else
        echo "ok: $what"
    fi
}

setup same
expect 0 "unchanged list passes" "no new entries (0 removed, 2 left)" "$base"

setup removed
printf '# header\n\ncore internal/a internal/core\n' >"$root/$list"
expect 0 "a removed entry passes" "(1 removed, 1 left)" "$base"

setup added
printf 'core internal/a internal/core\ncore internal/new internal/core\ngorm internal/b gorm.io/gorm\n' >"$root/$list"
expect 1 "an added entry fails" "core internal/new internal/core" "$base"

setup swapped
printf 'core internal/a internal/core\ngorm internal/c gorm.io/gorm\n' >"$root/$list"
expect 1 "a moved package can't keep its exception (same count, new entry)" "gorm internal/c gorm.io/gorm" "$base"

setup cosmetic
printf '# new comment\n\n\ncore   internal/a internal/core   \n\tgorm internal/b gorm.io/gorm\n' >"$root/$list"
expect 0 "comments, blank lines and spacing don't count" "no new entries" "$base"

setup nobase
rm -f "$root/.git/index"
empty=$(git -C "$root" write-tree)
expect 0 "a base without the list passes (the PR that adds it)" "nothing to compare" "$empty"

setup unknown
expect 2 "an unknown base is a usage error" "unknown base" "no-such-ref"
expect 2 "no argument is a usage error" "usage:"

setup missing
rm "$root/$list"
expect 2 "a missing list is an error" "is missing" "$base"

if [ "$failures" -ne 0 ]; then
    echo "$failures test(s) failed"
    exit 1
fi
echo "all archtest-allowlist-check tests passed"
