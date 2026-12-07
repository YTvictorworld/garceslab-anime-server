#!/usr/bin/env bash
# Tests for docs-index.sh. Run: bash scripts/docs-index_test.sh
# Its docs/ paths are made-up fixtures, so links-check.sh skips them:
# links-check: no-docs-paths
set -uo pipefail

script="$(cd "$(dirname "$0")" && pwd)/docs-index.sh"
failures=0
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# A small docs/ with two topics and three pages, in a fresh folder per test.
setup() {
    root="$work/$1"
    mkdir -p "$root/docs/topic-a" "$root/docs/topic-b" "$root/docs/images"
    printf '# Docs\n\nIntro.\n\n## A\n\n<!-- BEGIN GENERATED INDEX: topic-a -->\n<!-- END GENERATED INDEX: topic-a -->\n\nHand-written.\n\n## B\n\n<!-- BEGIN GENERATED INDEX: topic-b -->\n<!-- END GENERATED INDEX: topic-b -->\n' \
        >"$root/docs/README.md"
    printf 'not a page' >"$root/docs/images/shot.webp"
    page "$root/docs/topic-a/second.md" "Second [page]" "What the second | covers"
    page "$root/docs/topic-a/first.md" "First page" "What the first covers"
    page "$root/docs/topic-b/third-page.md" "Third page" "What the third covers"
}

# page <path> <title> <summary>
page() {
    printf '# %s\n<!-- summary: %s -->\n\nText.\n' "$2" "$3" >"$1"
}

# expect <wanted exit> <description> <wanted text or ""> <args...>
expect() {
    local want="$1" what="$2" text="$3" out code
    shift 3
    out=$(DOCS_ROOT="$root" bash "$script" "$@" 2>&1)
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
expect 1 "empty lists are stale" "the lists in docs/README.md are stale" --check
expect 0 "generating the lists works" "lists updated (3 pages in 2 topics)"
expect 0 "the generated lists pass --check" "up to date (3 pages in 2 topics)" --check
expect 0 "generating again changes nothing" "already up to date"
readme="$root/docs/README.md"
if grep -Fxq -- '| [First page](topic-a/first.md) | What the first covers |' "$readme" &&
    grep -Fxq -- '| [Second \[page\]](topic-a/second.md) | What the second \| covers |' "$readme" &&
    grep -Fxq -- '| [Third page](topic-b/third-page.md) | What the third covers |' "$readme" &&
    [ "$(grep -n 'topic-a/first.md' "$readme" | cut -d: -f1)" -lt "$(grep -n 'topic-a/second.md' "$readme" | cut -d: -f1)" ] &&
    [ "$(grep -n 'Hand-written.' "$readme" | cut -d: -f1)" -lt "$(grep -n 'topic-b/third-page.md' "$readme" | cut -d: -f1)" ] &&
    grep -Fxq 'Intro.' "$readme" && grep -Fxq 'Hand-written.' "$readme"; then
    echo "ok: one table per topic, A-Z by file name, escaped brackets and pipes, text outside the markers kept"
else
    echo "FAIL: unexpected lists"; sed 's/^/    /' "$readme"; failures=$((failures + 1))
fi

setup stale
DOCS_ROOT="$root" bash "$script" >/dev/null
page "$root/docs/topic-b/new.md" "New page" "What it covers"
expect 1 "a new page makes the lists stale" "+| [New page](topic-b/new.md) | What it covers |" --check
DOCS_ROOT="$root" bash "$script" >/dev/null
sed -i 's/^<!-- summary: What it covers -->$/<!-- summary: Something else -->/' "$root/docs/topic-b/new.md"
expect 1 "a changed summary makes the lists stale" "stale" --check
DOCS_ROOT="$root" bash "$script" >/dev/null
mkdir -p "$root/docs/topic-a"
mv "$root/docs/topic-b/new.md" "$root/docs/topic-a/new.md"
expect 1 "a page moved to another topic makes the lists stale" "+| [New page](topic-a/new.md)" --check

setup notitle
sed -i '1s/.*/First page/' "$root/docs/topic-a/first.md"
expect 1 "a page without a title line fails" "docs/topic-a/first.md: the first line must be the title" --check

setup emptytitle
sed -i '1s/.*/#  /' "$root/docs/topic-a/first.md"
expect 1 "an empty title fails" "the first line must be the title" --check

setup nosummary
sed -i '2d' "$root/docs/topic-a/first.md"
expect 1 "a page without a summary line fails" "docs/topic-a/first.md: the second line must be the summary" --check

setup emptysummary
sed -i '2s/.*/<!-- summary:  -->/' "$root/docs/topic-a/first.md"
expect 1 "an empty summary fails" "the second line must be the summary" --check

setup summarylater
sed -i '2s/.*//' "$root/docs/topic-a/first.md"
printf '<!-- summary: Too late -->\n' >>"$root/docs/topic-a/first.md"
expect 1 "a summary below the second line doesn't count" "the second line must be the summary" --check

setup loose
page "$root/docs/loose.md" "Loose" "Loose page"
expect 1 "a page outside a topic folder fails" "docs/loose.md: a page must sit in a topic folder" --check

setup nested
mkdir -p "$root/docs/topic-a/deeper"
page "$root/docs/topic-a/deeper/deep.md" "Deep" "Deep page"
expect 1 "a nested folder fails" "docs/topic-a/deeper: folders go one level deep only" --check

setup badname
page "$root/docs/topic-a/Bad Name.md" "Bad" "Bad page"
expect 1 "a page name with capitals or spaces fails, and is named" "docs/topic-a/Bad Name.md: only pages go in a topic folder" --check

setup imageinpage
printf 'x' >"$root/docs/topic-a/shot.png"
expect 1 "an image in a topic folder fails" "screenshots go in docs/images/" --check

setup badtopic
mkdir -p "$root/docs/Topic C"
page "$root/docs/Topic C/page.md" "Page" "A page"
expect 1 "a topic folder with capitals or spaces fails" "docs/Topic C: topic folder names" --check

setup emptytopic
mkdir -p "$root/docs/topic-c"
expect 1 "an empty topic folder fails" "docs/topic-c: empty topic folder" --check

setup nomarkers
mkdir -p "$root/docs/topic-c"
page "$root/docs/topic-c/page.md" "Page" "A page"
expect 1 "a topic folder without markers fails" 'needs exactly one "<!-- BEGIN GENERATED INDEX: topic-c -->"' --check

setup twomarkers
printf '<!-- BEGIN GENERATED INDEX: topic-a -->\n<!-- END GENERATED INDEX: topic-a -->\n' >>"$root/docs/README.md"
expect 1 "two marker pairs for one topic fail" "needs exactly one" --check

setup swapped
sed -i 's/BEGIN GENERATED INDEX: topic-b/TMP/; s/END GENERATED INDEX: topic-b/BEGIN GENERATED INDEX: topic-b/; s/TMP/END GENERATED INDEX: topic-b/' "$root/docs/README.md"
expect 1 "an END marker before its BEGIN fails" "must come before its END line" --check

setup orphan
rm -r "$root/docs/topic-b"
expect 1 "markers for a folder that doesn't exist fail" 'markers for "topic-b", but there is no topic folder docs/topic-b/' --check

setup crlf
DOCS_ROOT="$root" bash "$script" >/dev/null
sed -i 's/$/\r/' "$root/docs/topic-a/first.md"
expect 0 "Windows line endings in a page are fine" "up to date" --check

setup images
DOCS_ROOT="$root" bash "$script" >/dev/null
mkdir -p "$root/docs/images/sub"
printf 'x' >"$root/docs/images/sub/Any Name.PNG"
expect 0 "anything goes in docs/images/" "up to date" --check

expect 2 "an unknown argument is refused" "unknown argument" --chek

if [ "$failures" -gt 0 ]; then
    echo "$failures test(s) failed"
    exit 1
fi
echo "all docs-index tests passed"
