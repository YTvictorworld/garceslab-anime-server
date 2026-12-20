#!/usr/bin/env bash
# Tries the server's versioned database migrations (refactor step S-20) on a COPY of a data
# folder and checks that they change nothing but the schema_versions table.
#
# Usage:
#   scripts/migrations-check.sh <data folder>          # a folder with seanime.db and/or profiles.db
#   KEEP=1 scripts/migrations-check.sh <data folder>   # keep the work folder for a closer look
#
# The data folder is only read: its databases (with their -wal files) are copied to a work folder
# and everything runs on the copies. The script checks that the source files are unchanged at the
# end. Stop the server first, or copy its folder while it is stopped: a copy of a database taken
# while the server writes to it can be incomplete (WAL mode, docs/architecture/overview.md).
#
# For each database it records, before and after the migrations:
#   - the schema (every table, index and trigger with its SQL), without schema_versions;
#   - the number of rows of every table, and a checksum of their content (in any order);
#   - PRAGMA integrity_check and PRAGMA foreign_key_check.
# Expected changes (expected_schema_changes below: the settings DEFAULT dropped by #337) are
# reported as such and don't fail. It fails when the schema changes otherwise, a row count or a
# table's content changes, when a check isn't clean, or when running the
# migrations a second time changes anything (schema_versions included). It needs sqlite3 and Go.
set -euo pipefail

if [ "$#" -ne 1 ] || [ ! -d "$1" ]; then
    echo "usage: $0 <data folder with seanime.db and/or profiles.db>" >&2
    exit 2
fi
command -v sqlite3 >/dev/null || { echo "sqlite3 is needed" >&2; exit 2; }

src=$(cd "$1" && pwd)
repo=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/migrations-check.XXXXXX")
data="$work/data"
mkdir -p "$data"
if [ "${KEEP:-0}" != "1" ]; then
    trap 'rm -rf "$work"' EXIT
fi

dbs=()
for name in seanime.db profiles.db; do
    [ -f "$src/$name" ] && dbs+=("$name")
done
if [ "${#dbs[@]}" -eq 0 ]; then
    echo "no seanime.db or profiles.db in $src" >&2
    exit 2
fi

# The source files, to check at the end that nothing wrote to them.
checksums() {
    (cd "$src" && for f in seanime.db seanime.db-wal profiles.db profiles.db-wal; do
        [ -f "$f" ] && sha256sum "$f"
    done) || true
}
src_before=$(checksums)

for name in "${dbs[@]}"; do
    for suffix in "" -wal; do
        if [ -f "$src/$name$suffix" ]; then
            cp "$src/$name$suffix" "$data/$name$suffix"
            chmod u+w "$data/$name$suffix" # the source may be read-only
        fi
    done
    # Fold the copied WAL into the copy, so the copy is one self-contained file.
    sqlite3 "$data/$name" "PRAGMA wal_checkpoint(TRUNCATE);" >/dev/null
done

# dump <db> <out prefix>: schema, row counts, checks, schema_versions.
dump() {
    local db=$1 out=$2
    sqlite3 "$db" "SELECT type || ' ' || name || ' ON ' || tbl_name || char(10) || COALESCE(sql, '') FROM sqlite_master
        WHERE name NOT LIKE 'sqlite_%' AND name <> 'schema_versions' ORDER BY type, name;" > "$out.schema"
    : > "$out.rows"
    : > "$out.data"
    for table in $(sqlite3 "$db" "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'schema_versions' ORDER BY name;"); do
        printf '%s %s\n' "$table" "$(sqlite3 "$db" "SELECT COUNT(*) FROM \"$table\";")" >> "$out.rows"
        # The content of every row, in any order (a rebuilt table keeps its rows, maybe not their order).
        printf '%s %s\n' "$table" "$(sqlite3 -separator '|' "$db" "SELECT * FROM \"$table\";" | LC_ALL=C sort | sha256sum | cut -c1-16)" >> "$out.data"
    done
    sqlite3 "$db" "PRAGMA integrity_check;" > "$out.integrity"
    sqlite3 "$db" "PRAGMA foreign_key_check;" > "$out.fk"
    if [ "$(sqlite3 "$db" "SELECT COUNT(*) FROM sqlite_master WHERE name = 'schema_versions';")" = 1 ]; then
        sqlite3 "$db" "SELECT module || ' ' || version || ' ' || name FROM schema_versions ORDER BY module, version;" > "$out.versions"
    else
        : > "$out.versions"
    fi
}

for name in "${dbs[@]}"; do dump "$data/$name" "$work/before.$name"; done

# expected_schema_changes removes from a schema dump the changes the migrations are meant to make
# on a file from an older build, so only unexpected ones fail:
#   - #337 dropped the DEFAULT true of settings.rich_presence_use_media_title_status. GORM rebuilds
#     the table without it (settings version 2, or version 1 on a file that never ran versioned
#     migrations), and a rebuilt table's SQL starts with CREATE TABLE "settings"  ( (SQLite's text
#     after the rename) instead of CREATE TABLE `settings` (. The rows and values stay (the data
#     check compares the content of every table).
expected_schema_changes() {
    sed -E -e 's/^CREATE TABLE "settings"  \(/CREATE TABLE `settings` (/' \
        -e 's/(`rich_presence_use_media_title_status` numeric) DEFAULT true/\1/'
}

migrate() {
    (cd "$repo" && env -u TEST_ENV go run ./cmd/migrate-databases -datadir "$data" -on-a-copy) > "$work/migrate.$1.log" 2>&1 || {
        cat "$work/migrate.$1.log" >&2
        echo "FAIL: the migrations failed (run $1)" >&2
        exit 1
    }
}

migrate 1
for name in "${dbs[@]}"; do dump "$data/$name" "$work/after.$name"; done
migrate 2
for name in "${dbs[@]}"; do dump "$data/$name" "$work/again.$name"; done

fail=0
for name in "${dbs[@]}"; do
    echo "== $name"
    echo "   tables: $(wc -l < "$work/before.$name.rows"), rows: $(awk '{s+=$2} END {print s+0}' "$work/before.$name.rows")"
    for part in schema rows data; do
        if diff -u "$work/before.$name.$part" "$work/after.$name.$part" > "$work/diff.$name.$part"; then
            echo "   $part: unchanged"
        elif [ "$part" = schema ] && [ "$name" = seanime.db ] &&
            diff -q <(expected_schema_changes < "$work/before.$name.schema") <(expected_schema_changes < "$work/after.$name.schema") >/dev/null; then
            echo "   schema: only the expected change (settings.rich_presence_use_media_title_status loses its DEFAULT true, #337; the table is rebuilt, its rows kept: see the data line)"
        else
            echo "   $part: CHANGED"; cat "$work/diff.$name.$part"; fail=1
        fi
    done
    for part in integrity fk; do
        if ! diff -q "$work/before.$name.$part" "$work/after.$name.$part" >/dev/null; then
            echo "   $part: CHANGED"; diff -u "$work/before.$name.$part" "$work/after.$name.$part" || true; fail=1
        fi
    done
    if [ "$(cat "$work/after.$name.integrity")" = "ok" ]; then echo "   integrity_check: ok"; else echo "   integrity_check: $(cat "$work/after.$name.integrity")"; fail=1; fi
    if [ -s "$work/after.$name.fk" ]; then echo "   foreign_key_check: $(wc -l < "$work/after.$name.fk") problem(s) (also before: see diff above)"; [ -s "$work/before.$name.fk" ] || fail=1; else echo "   foreign_key_check: clean"; fi
    if [ -s "$work/before.$name.versions" ]; then echo "   schema_versions before: $(wc -l < "$work/before.$name.versions") row(s)"; fi
    echo "   schema_versions after: $(wc -l < "$work/after.$name.versions") row(s)"
    sed 's/^/     /' "$work/after.$name.versions"
    for part in schema rows data versions integrity fk; do
        if ! diff -q "$work/after.$name.$part" "$work/again.$name.$part" >/dev/null; then
            echo "   second run: $part CHANGED"; diff -u "$work/after.$name.$part" "$work/again.$name.$part" || true; fail=1
        fi
    done
    [ "$fail" = 0 ] && echo "   second run: nothing changed"
done

if [ "$(checksums)" != "$src_before" ]; then
    echo "FAIL: the source files changed while the check ran (was the server running?)" >&2
    fail=1
fi
if [ "${KEEP:-0}" = "1" ]; then echo "work folder: $work"; fi
if [ "$fail" != 0 ]; then
    echo "FAIL"
    exit 1
fi
echo "OK: the migrations only added schema_versions (and the expected changes reported above, if any)"
