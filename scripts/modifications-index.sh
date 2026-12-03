#!/usr/bin/env bash
# Builds the index of changes in MODIFICATIONS.md from the files in modifications/.
#
# Every change compared with Seanime has its own file, modifications/<topic>/<YYYY-MM>-<slug>.md
# (see modifications/README.md). This script checks those files and writes the list of them
# between the "BEGIN GENERATED INDEX" and "END GENERATED INDEX" markers of MODIFICATIONS.md:
# one section per topic folder (A-Z), newest change first.
#
# Usage:
#   scripts/modifications-index.sh           # rewrite the index in MODIFICATIONS.md
#   scripts/modifications-index.sh --check   # change nothing; fail if the index is stale or
#                                            # a file breaks the rules (what CI runs)
#
# MODIFICATIONS_ROOT=<dir> runs it on another folder (used by modifications-index_test.sh).
set -euo pipefail
export LC_ALL=C

check=0
case "${1:-}" in
  "") ;;
  --check) check=1 ;;
  -h | --help) sed -n '2,13p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
  *) echo "unknown argument: $1 (use --check or nothing)" >&2; exit 2 ;;
esac

root="${MODIFICATIONS_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}"
notice="$root/MODIFICATIONS.md"
dir="$root/modifications"
begin='<!-- BEGIN GENERATED INDEX -->'
end='<!-- END GENERATED INDEX -->'

errors=()
err() { errors+=("$1"); }

[ -f "$notice" ] || { echo "error: $notice not found" >&2; exit 1; }
[ -d "$dir" ] || { echo "error: $dir not found" >&2; exit 1; }

topic_re='^[a-z0-9]+(-[a-z0-9]+)*$'
name_re='^([0-9]{4}-(0[1-9]|1[0-2]))-[a-z0-9]+(-[a-z0-9]+)*\.md$'

records=()
while IFS= read -r -d '' path; do
  rel="${path#"$dir"/}"
  if [ -d "$path" ]; then
    case "$rel" in
      */*) err "modifications/$rel: folders go one level deep only (modifications/<topic>/)" ;;
      *) [[ "$rel" =~ $topic_re ]] || err "modifications/$rel: topic folder names use a-z, 0-9 and single hyphens" ;;
    esac
    continue
  fi
  case "$rel" in
    README.md) continue ;;
    */*/*) err "modifications/$rel: an entry must sit directly in a topic folder (modifications/<topic>/<file>.md)"; continue ;;
    */*) ;;
    *) err "modifications/$rel: an entry must sit in a topic folder (modifications/<topic>/<file>.md)"; continue ;;
  esac
  topic="${rel%%/*}"
  name="${rel#*/}"
  if ! [[ "$name" =~ $name_re ]]; then
    err "modifications/$rel: the file name must be <YYYY-MM>-<slug>.md (a-z, 0-9 and single hyphens)"
    continue
  fi
  month="${BASH_REMATCH[1]}"

  # The head of the entry: everything before the original "## " heading.
  title="" date="" files="" n=0
  while IFS= read -r line || [ -n "$line" ]; do
    n=$((n + 1))
    line="${line%$'\r'}"
    if [ "$n" -eq 1 ]; then
      if [[ "$line" == "# "* ]]; then title="${line#\# }"; fi
      continue
    fi
    if [[ "$line" == "## "* ]]; then break; fi
    case "$line" in
      "Date: "*) date="${line#Date: }" ;;
      "Files:"*) files="${line#Files:}" ;;
    esac
  done <"$path"

  title="${title//$'\t'/ }"
  ok=1
  if [[ -z "${title// /}" ]]; then err "modifications/$rel: the first line must be the title (\"# <what changed>\")"; ok=0; fi
  if [ -z "$date" ]; then
    err "modifications/$rel: missing the \"Date: YYYY-MM\" line"; ok=0
  elif [ "$date" != "$month" ]; then
    err "modifications/$rel: \"Date: $date\" doesn't match the file name ($month)"; ok=0
  fi
  if [[ -z "${files// /}" ]]; then err "modifications/$rel: missing the \"Files:\" line (the code paths the change touches)"; ok=0; fi
  if [ "$ok" -eq 1 ]; then records+=("$topic"$'\t'"$date"$'\t'"$name"$'\t'"$title"); fi
done < <(find "$dir" -mindepth 1 -print0)

nb=$(grep -cxF "$begin" "$notice" || true)
ne=$(grep -cxF "$end" "$notice" || true)
if [ "$nb" -ne 1 ] || [ "$ne" -ne 1 ]; then
  err "MODIFICATIONS.md: needs exactly one \"$begin\" line and one \"$end\" line"
elif [ "$(grep -nxF "$begin" "$notice" | cut -d: -f1)" -gt "$(grep -nxF "$end" "$notice" | cut -d: -f1)" ]; then
  err "MODIFICATIONS.md: \"$begin\" must come before \"$end\""
fi

if [ "${#errors[@]}" -gt 0 ]; then
  printf 'error: %s\n' "${errors[@]}" >&2
  exit 1
fi

index="$(mktemp)"
updated="$(mktemp)"
trap 'rm -f "$index" "$updated"' EXIT

# Topic A-Z, then newest month first, then file name.
if [ "${#records[@]}" -gt 0 ]; then
  printf '%s\n' "${records[@]}" | sort -t $'\t' -k1,1 -k2,2r -k3,3 |
    awk -F '\t' '
      $1 != topic { if (topic != "") print ""; topic = $1; print "### " topic; print "" }
      {
        t = $4
        gsub(/\\/, "\\\\", t); gsub(/\[/, "\\[", t); gsub(/\]/, "\\]", t)
        printf "- [%s · %s](modifications/%s/%s)\n", $2, t, $1, $3
      }' >"$index"
fi

awk -v begin="$begin" -v end="$end" -v index_file="$index" '
  $0 == begin { print; print ""; while ((getline l < index_file) > 0) print l; print ""; skip = 1; next }
  $0 == end { skip = 0 }
  !skip { print }' "$notice" >"$updated"

if [ "$check" -eq 1 ]; then
  if ! diff -u --label MODIFICATIONS.md --label "MODIFICATIONS.md (expected)" "$notice" "$updated"; then
    echo "error: the index in MODIFICATIONS.md is stale; run scripts/modifications-index.sh and commit the result" >&2
    exit 1
  fi
  echo "MODIFICATIONS.md index is up to date (${#records[@]} entries)."
else
  if cmp -s "$notice" "$updated"; then
    echo "MODIFICATIONS.md index already up to date (${#records[@]} entries)."
  else
    cat "$updated" >"$notice"
    echo "MODIFICATIONS.md index updated (${#records[@]} entries)."
  fi
fi
