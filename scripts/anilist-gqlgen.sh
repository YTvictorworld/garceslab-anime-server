#!/usr/bin/env bash
# Regenerates the AniList GraphQL client and types (client_gen.go, models_gen.go) of
# internal/modules/catalog/contracts/anilist from its queries/*.graphql and .gqlgenc.yml, then
# strips what gqlgenc writes and this code base doesn't keep:
#   - the "var AllMediaFormat = []MediaFormat{...}" lists of every enum (models_gen.go);
#   - the "var DocumentOperationNames = map[string]string{...}" map (client_gen.go).
# Nothing used them, and a contracts package has no package-level variables
# (docs/architecture/archtest.md). See docs/development/codegen.md, "The AniList client".
#
# Usage: scripts/anilist-gqlgen.sh                (runs gqlgenc: needs the network, it reads
#                                                  AniList's schema, then strips)
#        scripts/anilist-gqlgen.sh --strip-only   (only strips the files as they are)
set -euo pipefail

cd "$(dirname "$0")/.."
dir=internal/modules/catalog/contracts/anilist

case "${1:-}" in
"") (cd "$dir" && go run github.com/gqlgo/gqlgenc) ;;
--strip-only) ;;
*)
    echo "usage: $0 [--strip-only]" >&2
    exit 2
    ;;
esac

# strip FILE REGEX: deletes every block from a line matching REGEX to the next line "}" and
# the blank line after it.
strip() {
    START="$2" awk '
        skip == 1 { if ($0 == "}") skip = 2; next }
        skip == 2 { skip = 0; if ($0 == "") next }
        $0 ~ ENVIRON["START"] { skip = 1; next }
        { print }
    ' "$1" >"$1.tmp"
    mv "$1.tmp" "$1"
}

strip "$dir/models_gen.go" '^var All[A-Za-z0-9_]* = \[\][A-Za-z0-9_]*\{$'
strip "$dir/client_gen.go" '^var DocumentOperationNames = map\[string\]string\{$'
gofmt -w "$dir/models_gen.go" "$dir/client_gen.go"

if grep -nE '^var ' "$dir/models_gen.go" "$dir/client_gen.go"; then
    echo "anilist-gqlgen: the generated files still have package-level variables (above); strip them too" >&2
    exit 1
fi
echo "==> $dir regenerated (All* enum lists and DocumentOperationNames stripped)"
