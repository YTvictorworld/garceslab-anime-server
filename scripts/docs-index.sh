#!/usr/bin/env bash
# Builds the lists of pages in docs/README.md from the header of each page.
#
# Every page sits in a topic folder, docs/<topic>/<page>.md (screenshots in docs/images/), and
# starts with a two-line header:
#
#   # <Title of the page>
#   <!-- summary: <one line: what the page covers, for the index> -->
#
# docs/README.md has a pair of markers per topic folder:
#
#   <!-- BEGIN GENERATED INDEX: <topic> -->
#   <!-- END GENERATED INDEX: <topic> -->
#
# and this script writes, between them, a table of that folder's pages (A-Z by file name) with
# each page's title and summary. Everything outside the markers is written by hand.
#
# Usage:
#   scripts/docs-index.sh           # rewrite the lists in docs/README.md
#   scripts/docs-index.sh --check   # change nothing; fail if a list is stale or a page breaks
#                                   # the rules (what CI runs)
#
# DOCS_ROOT=<dir> runs it on another folder (used by docs-index_test.sh).
set -euo pipefail
export LC_ALL=C

check=0
case "${1:-}" in
  "") ;;
  --check) check=1 ;;
  -h | --help) sed -n '2,23p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
  *) echo "unknown argument: $1 (use --check or nothing)" >&2; exit 2 ;;
esac

root="${DOCS_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}"
dir="$root/docs"
readme="$dir/README.md"

errors=()
err() { errors+=("$1"); }

[ -d "$dir" ] || { echo "error: $dir not found" >&2; exit 1; }
[ -f "$readme" ] || { echo "error: $readme not found" >&2; exit 1; }

kebab='^[a-z0-9]+(-[a-z0-9]+)*$'
page_re='^[a-z0-9]+(-[a-z0-9]+)*\.md$'
summary_re='^<!-- summary: (.*[^ ]) -->$'

topics=()
records=()
while IFS= read -r -d '' path; do
  rel="${path#"$dir"/}"
  case "$rel" in
    images | images/*) continue ;;
  esac
  if [ -d "$path" ]; then
    case "$rel" in
      */*) err "docs/$rel: folders go one level deep only (docs/<topic>/<page>.md)" ;;
      *)
        if ! [[ "$rel" =~ $kebab ]]; then
          err "docs/$rel: topic folder names use a-z, 0-9 and single hyphens"
        elif [ -z "$(find "$path" -mindepth 1 -maxdepth 1 -print -quit)" ]; then
          err "docs/$rel: empty topic folder (git doesn't keep it); add a page or remove it"
        else
          topics+=("$rel")
        fi
        ;;
    esac
    continue
  fi
  case "$rel" in
    README.md) continue ;;
    */*/*) continue ;; # reported with its folder
    */*) ;;
    *) err "docs/$rel: a page must sit in a topic folder (docs/<topic>/<page>.md); screenshots go in docs/images/"; continue ;;
  esac
  topic="${rel%%/*}"
  name="${rel#*/}"
  if ! [[ "$name" =~ $page_re ]]; then
    err "docs/$rel: only pages go in a topic folder, named <name>.md in English (a-z, 0-9 and single hyphens); screenshots go in docs/images/"
    continue
  fi

  title="" summary=""
  { IFS= read -r title || true; IFS= read -r summary || true; } <"$path"
  title="${title%$'\r'}"
  summary="${summary%$'\r'}"
  ok=1
  if [[ "$title" == "# "* ]]; then title="${title#\# }"; else title=""; fi
  if ! [[ "$title" =~ [^[:space:]] ]]; then
    err "docs/$rel: the first line must be the title (\"# <title>\")"; ok=0
  fi
  if [[ "$summary" =~ $summary_re ]]; then summary="${BASH_REMATCH[1]}"; else summary=""; fi
  if ! [[ "$summary" =~ [^[:space:]] ]]; then
    err "docs/$rel: the second line must be the summary (\"<!-- summary: <one line> -->\")"; ok=0
  fi
  if [ "$ok" -eq 1 ]; then records+=("$topic"$'\t'"$name"$'\t'"${title//$'\t'/ }"$'\t'"${summary//$'\t'/ }"); fi
done < <(find "$dir" -mindepth 1 -print0 | sort -z)

# Markers: exactly one pair per topic folder, and none for a folder that doesn't exist.
begin_re='^<!-- BEGIN GENERATED INDEX: (.*) -->$'
end_re='^<!-- END GENERATED INDEX: (.*) -->$'
declare -A begins=() ends=() begin_line=() end_line=()
n=0
while IFS= read -r line || [ -n "$line" ]; do
  n=$((n + 1))
  line="${line%$'\r'}"
  if [[ "$line" =~ $begin_re ]]; then
    t="${BASH_REMATCH[1]}"; begins[$t]=$((${begins[$t]:-0} + 1)); begin_line[$t]=$n
  elif [[ "$line" =~ $end_re ]]; then
    t="${BASH_REMATCH[1]}"; ends[$t]=$((${ends[$t]:-0} + 1)); end_line[$t]=$n
  fi
done <"$readme"
for t in "${topics[@]}"; do
  if [ "${begins[$t]:-0}" -ne 1 ] || [ "${ends[$t]:-0}" -ne 1 ]; then
    err "docs/README.md: needs exactly one \"<!-- BEGIN GENERATED INDEX: $t -->\" line and one \"<!-- END GENERATED INDEX: $t -->\" line for the folder docs/$t/"
  elif [ "${begin_line[$t]}" -gt "${end_line[$t]}" ]; then
    err "docs/README.md: \"<!-- BEGIN GENERATED INDEX: $t -->\" must come before its END line"
  fi
done
for t in "${!begins[@]}" "${!ends[@]}"; do
  [ -d "$dir/$t" ] && [[ "$t" =~ $kebab ]] || err "docs/README.md: markers for \"$t\", but there is no topic folder docs/$t/"
done

if [ "${#errors[@]}" -gt 0 ]; then
  printf 'error: %s\n' "${errors[@]}" | sort -u >&2
  exit 1
fi

tables="$(mktemp)"
updated="$(mktemp)"
trap 'rm -f "$tables" "$updated"' EXIT

if [ "${#records[@]}" -gt 0 ]; then
  printf '%s\n' "${records[@]}" | sort -t $'\t' -k1,1 -k2,2 >"$tables"
fi

awk -F '\t' -v tables="$tables" '
  function esc(s) { gsub(/\\/, "\\\\", s); gsub(/\|/, "\\|", s); return s }
  BEGIN {
    while ((getline l < tables) > 0) {
      split(l, f, "\t")
      t = esc(f[3]); gsub(/\[/, "\\[", t); gsub(/\]/, "\\]", t)
      rows[f[1]] = rows[f[1]] sprintf("| [%s](%s/%s) | %s |\n", t, f[1], f[2], esc(f[4]))
    }
  }
  {
    line = $0; sub(/\r$/, "", line)
    if (line ~ /^<!-- BEGIN GENERATED INDEX: .* -->$/) {
      topic = line; sub(/^<!-- BEGIN GENERATED INDEX: /, "", topic); sub(/ -->$/, "", topic)
      print
      print ""
      print "| Page | What it covers |"
      print "|---|---|"
      printf "%s", rows[topic]
      print ""
      skip = 1
      next
    }
    if (line ~ /^<!-- END GENERATED INDEX: .* -->$/) skip = 0
    if (!skip) print
  }' "$readme" >"$updated"

if [ "$check" -eq 1 ]; then
  if ! diff -u --label docs/README.md --label "docs/README.md (expected)" "$readme" "$updated"; then
    echo "error: the lists in docs/README.md are stale; run scripts/docs-index.sh and commit the result" >&2
    exit 1
  fi
  echo "docs/README.md lists are up to date (${#records[@]} pages in ${#topics[@]} topics)."
else
  if cmp -s "$readme" "$updated"; then
    echo "docs/README.md lists already up to date (${#records[@]} pages in ${#topics[@]} topics)."
  else
    cat "$updated" >"$readme"
    echo "docs/README.md lists updated (${#records[@]} pages in ${#topics[@]} topics)."
  fi
fi
