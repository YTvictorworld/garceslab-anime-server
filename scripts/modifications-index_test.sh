#!/usr/bin/env bash
# Tests for modifications-index.sh. Run: bash scripts/modifications-index_test.sh
set -uo pipefail

script="$(cd "$(dirname "$0")" && pwd)/modifications-index.sh"
failures=0
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# A small MODIFICATIONS.md and two entries, in a fresh folder per test.
setup() {
    root="$work/$1"
    mkdir -p "$root/modifications/topic-a" "$root/modifications/topic-b"
    printf '# Modifications\n\nIntro.\n\n<!-- BEGIN GENERATED INDEX -->\n<!-- END GENERATED INDEX -->\n' \
        >"$root/MODIFICATIONS.md"
    printf 'How to add one.\n' >"$root/modifications/README.md"
    entry "$root/modifications/topic-a/2026-11-first-1.md" "First change (#1)" 2026-11
    entry "$root/modifications/topic-a/2026-12-second.md" "Second [change] without a number" 2026-12
    entry "$root/modifications/topic-b/2026-12-third-3.md" "Third change (#3)" 2026-12
}

# entry <path> <title> <date>
entry() {
    printf '# %s\n\nDate: %s\nFiles: `internal/x/x.go`\n\n## %s (something)\n\n- Text.\n' "$2" "$3" "$3" >"$1"
}

# expect <wanted exit> <description> <wanted text or ""> <args...>
expect() {
    local want="$1" what="$2" text="$3" out code
    shift 3
    out=$(MODIFICATIONS_ROOT="$root" bash "$script" "$@" 2>&1)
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

setup fresh
expect 1 "an empty index is stale" "the index in MODIFICATIONS.md is stale" --check
expect 0 "generating the index works" "index updated (3 entries)"
expect 0 "the generated index passes --check" "up to date (3 entries)" --check
expect 0 "generating again changes nothing" "already up to date"
if grep -Fxq -- '- [2026-12 · Second \[change\] without a number](modifications/topic-a/2026-12-second.md)' "$root/MODIFICATIONS.md" &&
    [[ "$(grep -m1 '^- \[' "$root/MODIFICATIONS.md")" == "- [2026-12 "* ]] &&
    grep -Fxq '### topic-b' "$root/MODIFICATIONS.md" && grep -Fxq 'Intro.' "$root/MODIFICATIONS.md"; then
    echo "ok: topics, newest first, escaped brackets, a title without a number, text outside the markers kept"
else
    echo "FAIL: unexpected index"; sed 's/^/    /' "$root/MODIFICATIONS.md"; failures=$((failures + 1))
fi

setup stale
MODIFICATIONS_ROOT="$root" bash "$script" >/dev/null
entry "$root/modifications/topic-b/2027-01-new.md" "New change" 2027-01
expect 1 "a new entry makes the index stale" "+- [2027-01 · New change]" --check
MODIFICATIONS_ROOT="$root" bash "$script" >/dev/null
sed -i 's/^# New change$/# Renamed change/' "$root/modifications/topic-b/2027-01-new.md"
expect 1 "a changed title makes the index stale" "stale" --check

setup nodate
sed -i '/^Date:/d' "$root/modifications/topic-a/2026-11-first-1.md"
expect 1 "an entry without Date fails" 'topic-a/2026-11-first-1.md: missing the "Date: YYYY-MM" line' --check

setup datebelow
sed -i '/^Date:/d' "$root/modifications/topic-a/2026-11-first-1.md"
printf 'Date: 2026-11\n' >>"$root/modifications/topic-a/2026-11-first-1.md"
expect 1 "a Date line inside the description doesn't count" 'missing the "Date: YYYY-MM" line' --check

setup nofiles
sed -i '/^Files:/d' "$root/modifications/topic-a/2026-11-first-1.md"
expect 1 "an entry without Files fails" 'missing the "Files:" line' --check

setup emptyfiles
sed -i 's/^Files:.*/Files:  /' "$root/modifications/topic-a/2026-11-first-1.md"
expect 1 "an empty Files line fails" 'missing the "Files:" line' --check

setup baddate
sed -i 's/^Date: 2026-11$/Date: 2026-10/' "$root/modifications/topic-a/2026-11-first-1.md"
expect 1 "a Date that doesn't match the file name fails" "doesn't match the file name (2026-11)" --check

setup notitle
sed -i '1s/.*/First change/' "$root/modifications/topic-a/2026-11-first-1.md"
expect 1 "an entry without a title line fails" "the first line must be the title" --check

setup outside
entry "$root/modifications/2026-11-loose.md" "Loose" 2026-11
expect 1 "an entry outside a topic folder fails" "modifications/2026-11-loose.md: an entry must sit in a topic folder" --check

setup nested
mkdir -p "$root/modifications/topic-a/deeper"
entry "$root/modifications/topic-a/deeper/2026-11-deep.md" "Deep" 2026-11
expect 1 "a nested folder fails" "folders go one level deep only" --check

setup spaces
entry "$root/modifications/topic-a/2026-11 with spaces.md" "Spaces" 2026-11
expect 1 "a file name with spaces fails, and is named" "modifications/topic-a/2026-11 with spaces.md: the file name must be" --check

setup badtopic
mkdir -p "$root/modifications/Topic C"
expect 1 "a topic folder with capitals or spaces fails" "modifications/Topic C: topic folder names" --check

setup nomarkers
sed -i '/GENERATED INDEX/d' "$root/MODIFICATIONS.md"
expect 1 "MODIFICATIONS.md without the markers fails" "needs exactly one" --check

setup crlf
MODIFICATIONS_ROOT="$root" bash "$script" >/dev/null
sed -i 's/$/\r/' "$root/modifications/topic-a/2026-11-first-1.md"
expect 0 "Windows line endings in an entry are fine" "up to date" --check

expect 2 "an unknown argument is refused" "unknown argument" --chek

if [ "$failures" -gt 0 ]; then
    echo "$failures test(s) failed"
    exit 1
fi
echo "all modifications-index tests passed"
