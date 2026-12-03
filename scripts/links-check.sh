#!/usr/bin/env bash
# Checks that relative links in the repository's Markdown files point to files that exist, and
# that every docs/<page>.md path named in code, scripts and workflows exists too. Moving or
# renaming a page then fails CI until every link to it is fixed.
#
# What it checks:
#   - in every Markdown file (*.md) of the repository: [text](target), ![alt](target),
#     reference definitions ("[name]: target") and src="target" / href="target" in HTML tags.
#     A relative target must exist (a file or a folder), relative to the Markdown file; a
#     target starting with "/" is relative to the repository root. Web links (https:, mailto:,
#     ...) and links to a heading of the same page (#...) are not checked, nor is the heading
#     part of a link (page.md#heading checks page.md only). Code blocks and `code` are skipped.
#   - in every tracked text file: a path that starts with docs/ and ends in .md (for example
#     "see docs/development/codegen.md" in a Go comment) must exist, relative to the repository
#     root. Paths inside web links (.../blob/main/docs/...) and the text of a web link
#     ("[docs/x.md](https://...)", a page of another repository) don't count. A file with the
#     line "# links-check: no-docs-paths" (test fixtures) is skipped by this second check.
#
# Usage:
#   scripts/links-check.sh       # prints every broken link and exits 1 if there is one
#
# LINKS_ROOT=<dir> runs it on another git folder (used by links-check_test.sh).
set -euo pipefail
export LC_ALL=C

case "${1:-}" in
  "") ;;
  -h | --help) sed -n '2,22p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
  *) echo "unknown argument: $1 (the script takes none)" >&2; exit 2 ;;
esac

root="${LINKS_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}"
cd "$root"
git rev-parse --is-inside-work-tree >/dev/null 2>&1 || { echo "error: $root is not a git work tree" >&2; exit 1; }

# Tracked files and new files not ignored by .gitignore, that still exist on disk.
files() { git ls-files -z --cached --others --exclude-standard -- "$@" | xargs -0 -r ls -d -- 2>/dev/null || true; }

errors=()
links=0

# Prints "line<TAB>target" for every link of a Markdown file.
extract_links() {
  # Only POSIX awk regular expressions (no {m,n}): CI's awk is mawk.
  awk '
    function emit(t) { if (t != "") printf "%d\t%s\n", NR, t }
    {
      line = $0
      sub(/\r$/, "", line)
      # Fenced code blocks (``` or ~~~, up to three spaces of indent).
      if (match(line, /^ ? ? ?(```|~~~)/)) {
        f = substr(line, RSTART, RLENGTH); gsub(/ /, "", f); f = substr(f, 1, 3)
        if (fence == "") { fence = f; next }
        if (f == fence) { fence = ""; next }
      }
      if (fence != "") next
      # Inline code: drop `...` spans.
      gsub(/`[^`]*`/, "", line)
      # Reference definitions: [name]: target (not footnotes, [^1]: text)
      if (match(line, /^ ? ? ?\[[^]^][^]]*\]:[ \t]+[^ \t]+/)) {
        d = substr(line, RSTART, RLENGTH); sub(/^ ? ? ?\[[^]]+\]:[ \t]+/, "", d)
        sub(/^</, "", d); sub(/>$/, "", d)
        emit(d)
      }
      # Inline links and images: ](target) or ](target "title") or ](<target>)
      s = line
      while ((i = index(s, "](")) > 0) {
        s = substr(s, i + 2)
        if (substr(s, 1, 1) == "<") {
          j = index(s, ">"); if (j == 0) break
          emit(substr(s, 2, j - 2)); s = substr(s, j + 1); continue
        }
        if (match(s, /^[^ \t)]+/)) {
          t = substr(s, 1, RLENGTH)
          # A target may hold balanced parentheses: (main)/page.tsx
          rest = substr(s, RLENGTH + 1)
          while (gsub(/\(/, "(", t) > gsub(/\)/, ")", t) && substr(rest, 1, 1) == ")") {
            t = t ")"; rest = substr(rest, 2)
            if (match(rest, /^[^ \t)]+/)) { t = t substr(rest, 1, RLENGTH); rest = substr(rest, RLENGTH + 1) }
          }
          emit(t); s = rest
        }
      }
      # HTML: src="..." and href="..."
      s = line
      while (match(s, /(src|href)="[^"]*"/)) {
        a = substr(s, RSTART, RLENGTH); sub(/^[a-z]+="/, "", a); sub(/"$/, "", a)
        emit(a); s = substr(s, RSTART + RLENGTH)
      }
    }' "$1"
}

# check <file> <line> <target> <path to test>
check() {
  links=$((links + 1))
  [ -e "$4" ] || errors+=("$1:$2: broken link to $3 (${4#./} doesn't exist)")
}

while IFS= read -r md; do
  dir="$(dirname "$md")"
  # A command substitution, so that an awk error stops the script instead of finding no links.
  found="$(extract_links "$md")"
  [ -n "$found" ] || continue
  while IFS=$'\t' read -r n target; do
    case "$target" in
      \#* | *://* | mailto:* | tel:* | data:*) continue ;;
    esac
    path="${target%%#*}"
    path="${path%%\?*}"
    path="${path//%20/ }"
    [ -n "$path" ] || continue
    if [[ "$path" == /* ]]; then
      check "$md" "$n" "$target" "${path#/}"
    else
      check "$md" "$n" "$target" "$dir/$path"
    fi
  done <<<"$found"
done < <(files '*.md')

# docs/<page>.md paths named anywhere (code comments, scripts, workflows, Markdown text). The
# text of a web link ("[docs/x.md](https://...)", a page of another repository) doesn't count,
# and Markdown link targets were checked above (relative to their file).
mention='(^|[^A-Za-z0-9_./-])docs/[A-Za-z0-9_./-]*[A-Za-z0-9_-]\.md'
while IFS= read -r f; do
  if grep -qxF '# links-check: no-docs-paths' -- "$f"; then continue; fi
  while IFS=: read -r n match; do
    path="docs/${match#*docs/}"
    errs=${#errors[@]}
    check "$f" "$n" "$path" "$path"
    if [ "${#errors[@]}" -gt "$errs" ]; then
      errors[-1]="$f:$n: names $path, which doesn't exist"
    fi
  done < <(sed -E -e 's/\[[^]]*\]\([a-z]+:[^)]*\)//g' -e 's/\]\([^)]*\)/]/g' -e 's/^ {0,3}\[[^]]+\]:.*//' -- "$f" |
    grep -noE "$mention" || true)
done < <(files | tr '\n' '\0' | xargs -0 -r grep -lIE "$mention" -- 2>/dev/null || true)

if [ "${#errors[@]}" -gt 0 ]; then
  printf 'error: %s\n' "${errors[@]}" >&2
  echo "error: ${#errors[@]} broken link(s); fix the path, or the link if the file moved" >&2
  exit 1
fi
echo "All $links relative links and docs paths point to files that exist."
