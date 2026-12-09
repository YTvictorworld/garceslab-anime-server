#!/usr/bin/env bash
# Decides whether a pull request may be "ready" (see CONTRIBUTING.md, "When a PR is ready").
#
# A PR whose title does NOT start with "(WIP)" must have:
#   1. a linked issue in its body ("Closes #N", "Fixes #N" or "Resolves #N"),
#   2. every checkbox of the PR template ticked ("- [x]"; write "n/a" next to the ones that
#      don't apply and tick them),
#   3. every required CI job finished with success,
#   4. a Conventional Commit title ("type(scope): description"): it becomes the squash
#      commit on main, the only merge method allowed,
#   5. the "Self-review done" box of the template (ticked, like every box: rule 2) and a
#      "Self-review" section that says something besides the template's empty labels
#      (CONTRIBUTING.md, "Self-review before you push").
# If one of them is missing, this script fails. A "(WIP)" title always passes, and the
# script lists what is still missing.
#
# Inputs (environment):
#   PR_TITLE, PR_BODY      the pull request's title and body
#   REQUIRED_CHECKS        required CI job names, one per line
#   CHECK_RESULTS          optional: "<name>\t<status>\t<conclusion>" lines to use instead of
#                          asking GitHub (used by the tests)
#   GITHUB_REPOSITORY, HEAD_SHA, GH_TOKEN   to read the check runs with `gh` otherwise
#   WAIT_SECONDS           how long to wait for running checks (default 0: don't wait)
#
# Exit codes: 0 ready (or WIP), 1 not ready.
set -euo pipefail

title="${PR_TITLE:-}"
body="${PR_BODY:-}"
wait_seconds="${WAIT_SECONDS:-0}"
problems=()

# 1. Linked issue.
if ! grep -Eiq '(close[sd]?|fix(e[sd])?|resolve[sd]?)[[:space:]]+#[0-9]+' <<<"$body"; then
    problems+=("no linked issue in the description (add \"Closes #N\")")
fi

# 2. Template checkboxes.
unchecked=$(grep -Ec '^[[:space:]]*[-*][[:space:]]+\[[[:space:]]\]' <<<"$body" || true)
if [ "$unchecked" -gt 0 ]; then
    problems+=("$unchecked checklist item(s) not ticked (tick them, or write \"n/a\" and tick)")
fi

# 3. Required CI jobs.
read_checks() {
    if [ -n "${CHECK_RESULTS:-}" ]; then
        printf '%s\n' "$CHECK_RESULTS"
        return
    fi
    # Latest run of every check on the head commit. Re-runs of skipped jobs are ignored, so an
    # older real result wins over a newer "skipped".
    gh api "repos/$GITHUB_REPOSITORY/commits/$HEAD_SHA/check-runs?per_page=100" --paginate \
        --jq '.check_runs[] | select(.conclusion != "skipped") | [.started_at, .name, .status, (.conclusion // "")] | @tsv' |
        sort -r | awk -F'\t' '!seen[$2]++ { print $2 "\t" $3 "\t" $4 }'
}

check_state() { # prints "missing", "pending", "success" or the failing conclusion
    local name="$1" line
    line=$(awk -F'\t' -v n="$name" '$1 == n { print; exit }' <<<"$checks")
    if [ -z "$line" ]; then echo missing; return; fi
    local status conclusion
    status=$(cut -f2 <<<"$line")
    conclusion=$(cut -f3 <<<"$line")
    if [ "$status" != "completed" ]; then echo pending; return; fi
    echo "$conclusion"
}

deadline=$(( $(date +%s) + wait_seconds ))
while :; do
    checks=$(read_checks)
    pending=0
    while IFS= read -r name; do
        [ -z "$name" ] && continue
        state=$(check_state "$name")
        if [ "$state" = pending ]; then pending=1; fi
    done <<<"${REQUIRED_CHECKS:-}"
    if [ "$pending" -eq 0 ] || [ "$(date +%s)" -ge "$deadline" ]; then break; fi
    echo "Waiting for the required checks to finish..."
    sleep 30
done

while IFS= read -r name; do
    [ -z "$name" ] && continue
    state=$(check_state "$name")
    if [ "$state" != success ]; then
        problems+=("required check \"$name\" is $state")
    fi
done <<<"${REQUIRED_CHECKS:-}"

# 4. The title. Only squash merge is allowed and the PR title becomes the commit on main, so
# it must be a Conventional Commit: "type(scope): description" (scope and "!" optional).
# A "(WIP)" title is checked without its prefix, so the list shows what is still missing.
title_types="feat|fix|docs|test|ci|build|chore|refactor|perf|style|revert|deps"
title_re="^(${title_types})(\([A-Za-z0-9][A-Za-z0-9._/-]*\))?!?: [^[:space:]]"
commit_title="${title#"(WIP)"}"
commit_title="${commit_title#"${commit_title%%[![:space:]]*}"}"
if [[ "$commit_title" == *"(WIP)"* ]]; then
    problems+=("the title has \"(WIP)\" in it: \"(WIP)\" only counts at the start, and the title becomes the commit on main")
elif ! [[ "$commit_title" =~ $title_re ]]; then
    problems+=("the title is not a Conventional Commit (\"type(scope): description\", type one of ${title_types//|/, }); it becomes the squash commit on main")
fi

# 5. Self-review (see the header). Deleting the box or the section must not make a PR look ready.
if ! grep -Eiq '^[[:space:]]*[-*][[:space:]]+\[[xX[:space:]]\][[:space:]]+(\*\*)?Self-review done' <<<"$body"; then
    problems+=("the \"Self-review done\" box is missing (copy it from the PR template and tick it)")
fi
self_review_heading='^[[:space:]]*##+[[:space:]]+Self-review[[:space:]]*$'
if ! grep -Eq "$self_review_heading" <<<"$body"; then
    problems+=("no \"## Self-review\" section in the description (copy it from the PR template)")
else
    # The section's text: from the heading to the next heading, without
    # HTML comments, blank lines and the template's empty labels ("- **Found:**").
    self_review=$(awk -v heading="$self_review_heading" '
        /^[[:space:]]*#+[[:space:]]/ { in_section = ($0 ~ heading); next }
        !in_section { next }
        {
            line = $0
            out = ""
            while (line != "") {
                if (in_comment) {
                    end = index(line, "-->")
                    if (end == 0) { line = "" } else { line = substr(line, end + 3); in_comment = 0 }
                } else {
                    start = index(line, "<!--")
                    if (start == 0) { out = out line; line = "" }
                    else { out = out substr(line, 1, start - 1); line = substr(line, start + 4); in_comment = 1 }
                }
            }
            if (out ~ /^[[:space:]]*$/) next
            if (out ~ /^[[:space:]]*[-*][[:space:]]+\*\*[^*]+:\*\*[[:space:]]*$/) next
            print out
        }
    ' <<<"$body")
    if [ -z "$self_review" ]; then
        problems+=("the \"Self-review\" section is empty (say what you found, fixed and dismissed; \"nothing found\" is fine)")
    fi
fi

is_wip=0
if [[ "$title" == "(WIP)"* ]]; then is_wip=1; fi

if [ "${#problems[@]}" -eq 0 ]; then
    if [ "$is_wip" -eq 1 ]; then
        echo "Everything is in place: remove \"(WIP)\" from the title and mark the PR ready for review."
    else
        echo "Ready: linked issue, checklist ticked, self-review written, every required check passed and a Conventional Commit title."
    fi
    exit 0
fi

echo "Not ready yet:"
for p in "${problems[@]}"; do echo "  - $p"; done
if [ "$is_wip" -eq 1 ]; then
    echo "The title starts with \"(WIP)\", so this is fine for now (keep the PR as a draft)."
    exit 0
fi
echo "Fix the above, or start the title with \"(WIP)\" and keep the PR as a draft."
exit 1
