#!/usr/bin/env bash
# Tests for links-check.sh. Run: bash scripts/links-check_test.sh
# Its docs/ paths are made-up fixtures, so links-check.sh skips them:
# links-check: no-docs-paths
set -uo pipefail

script="$(cd "$(dirname "$0")" && pwd)/links-check.sh"
failures=0
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# A small git repository whose links all work, in a fresh folder per test.
setup() {
    root="$work/$1"
    mkdir -p "$root/docs/topic" "$root/docs/images" "$root/src/(main)" "$root/internal/x"
    git -C "$root" init -q
    printf 'ignored/\n' >"$root/.gitignore"
    printf 'x' >"$root/docs/images/shot.webp"
    printf 'x' >"$root/src/(main)/page.tsx"
    printf 'x' >"$root/NOTICE"
    cat >"$root/README.md" <<'EOF'
# Project

See [the page](docs/topic/page.md), [a heading](docs/topic/page.md#a-heading),
[the folder](docs/topic/), [from the root](/NOTICE "title") and [here](#project).
<img src="docs/images/shot.webp" alt="shot"/> ![shot](docs/images/shot.webp)
Code: [page](src/(main)/page.tsx). Web: [site](https://example.com/x.md), [mail](mailto:a@example.com).
Another repository: [docs/other.md](https://example.com/blob/main/docs/other.md).

[ref]: docs/topic/page.md
EOF
    cat >"$root/docs/topic/page.md" <<'EOF'
# Page

Back to [the README](../../README.md) and the [image](../images/shot.webp).

```markdown
[not checked](missing.md)
```

Also not checked: `[inline](missing.md)`.
EOF
    printf '// See docs/topic/page.md and https://example.com/blob/main/docs/other.md.\npackage x\n' \
        >"$root/internal/x/x.go"
    git -C "$root" add -A
}

# expect <wanted exit> <description> <wanted text or "">
expect() {
    local want="$1" what="$2" text="$3" out code
    out=$(LINKS_ROOT="$root" bash "$script" "${@:4}" 2>&1)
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
expect 0 "working links, folders, headings, the root, parentheses, web links and code pass" "All 11 relative links"

setup moved
git -C "$root" mv docs/topic/page.md docs/page.md
expect 1 "moving a page breaks the links to it" "README.md:3: broken link to docs/topic/page.md"
out=$(LINKS_ROOT="$root" bash "$script" 2>&1)
for want in "README.md:3: broken link to docs/topic/page.md#a-heading (docs/topic/page.md doesn't exist)" "README.md:9: broken link to docs/topic/page.md" \
    "docs/page.md:3: broken link to ../../README.md" "docs/page.md:3: broken link to ../images/shot.webp" \
    "internal/x/x.go:1: names docs/topic/page.md, which doesn't exist" "error: 6 broken link(s)"; do
    if grep -Fq -- "$want" <<<"$out"; then echo "ok: moved page reports \"$want\""; else
        echo "FAIL: moved page lacks \"$want\""; echo "$out" | sed 's/^/    /'; failures=$((failures + 1)); fi
done

setup image
printf '![gone](docs/images/gone.webp)\n' >>"$root/README.md"
expect 1 "a missing image fails" "README.md:10: broken link to docs/images/gone.webp"

setup html
printf '<a href="docs/gone.md">gone</a>\n' >>"$root/docs/topic/page.md"
expect 1 "a missing href in HTML fails" "docs/topic/page.md:10: broken link to docs/gone.md (docs/topic/docs/gone.md doesn't exist)"

setup reference
printf '[gone]: ../gone.md\n' >>"$root/docs/topic/page.md"
expect 1 "a missing reference definition fails" "broken link to ../gone.md"

setup footnote
printf 'Text.[^1]\n\n[^1]: Not a link target.\n' >>"$root/docs/topic/page.md"
expect 0 "a footnote is not a reference definition" "All 11 relative links"

setup rootrelative
printf '[gone](/GONE)\n' >>"$root/README.md"
expect 1 "a missing root-relative link fails" "README.md:10: broken link to /GONE (GONE doesn't exist)"

setup spaces
mkdir -p "$root/docs/with space"
printf 'x' >"$root/docs/with space/a.md"
printf '[ok](docs/with%%20space/a.md) [ok](<docs/with space/a.md>)\n' >>"$root/README.md"
expect 0 "%20 and <...> targets with spaces work" "All 13 relative links"

setup mention
printf '# see docs/gone.md\n' >"$root/internal/x/run.sh"
git -C "$root" add internal/x/run.sh
expect 1 "a docs/ path in a script that doesn't exist fails" "internal/x/run.sh:1: names docs/gone.md, which doesn't exist"

setup optout
printf '#!/bin/sh\n# links-check: no-docs-paths\n# docs/gone.md is a fixture\n' >"$root/internal/x/fixture_test.sh"
expect 0 "a file with the opt-out line is skipped by the docs/ path check" "All 11 relative links"
printf '[gone](gone.md)\n# links-check: no-docs-paths\n' >"$root/fixture.md"
expect 1 "the opt-out line doesn't skip Markdown links" "fixture.md:1: broken link to gone.md"

setup mentionmd
printf 'Files: `docs/gone.md`\n' >>"$root/docs/topic/page.md"
expect 1 "a docs/ path in Markdown text fails too" "names docs/gone.md"

setup untracked
printf '[gone](gone.md)\n' >"$root/new.md"
expect 1 "a new file not yet added to git is checked" "new.md:1: broken link to gone.md"

setup ignored
mkdir -p "$root/ignored"
printf '[gone](gone.md) docs/gone.md\n' >"$root/ignored/x.md"
expect 0 "files ignored by .gitignore are not checked" "All 11 relative links"

setup deleted
rm "$root/internal/x/x.go"
expect 0 "a tracked file deleted on disk is skipped" "All 10 relative links"

setup crlf
sed -i 's/$/\r/' "$root/README.md"
expect 0 "Windows line endings are fine" "All 11 relative links"

setup args
expect 2 "an argument is refused" "unknown argument" --check

if [ "$failures" -gt 0 ]; then
    echo "$failures test(s) failed"
    exit 1
fi
echo "all links-check tests passed"
