#!/usr/bin/env bash
# Drops the databases the integration tests leave behind in the reference Postgres.
#
# The tests drop their own databases when they pass (see testdb/testdb.go) and
# record.sh drops a recording database when it succeeds. What stays: the
# databases of failed tests, of runs that were killed, and everything created
# with KEEP_DB=true / MEDUSA_TEST_KEEP_DB=true.
#
#   integration-tests/clean-dbs.sh [prefix]          (list what would be dropped)
#   integration-tests/clean-dbs.sh --drop [prefix]   (drop it)
#
# prefix is the MEDUSA_TEST_DB_PREFIX / REC_DB prefix of the runs to clean
# (for example "reg_"); without it the unprefixed harness databases are
# selected. Only the names of the harnesses match:
#   <prefix>medusa_http_go_*   Go runs of the http-diff scenarios
#   <prefix>medusa_diff_go_*   Go runs of the modules-diff cases (and <prefix>medusa_diff_go)
#   <prefix>gen_go             the db-generate run
#   <prefix>rec_*              recording databases of record-all.py (REC_DB=rec_w1 ...)
#   <prefix>medusa_http_rec*   recording databases of record.sh
# Template and reference databases (medusa_ref*, *_ref_*, medusa_http, ...) never match.
set -euo pipefail

PG_CONTAINER="${PG_CONTAINER:-medusago-ref-pg}"
drop=false
prefix=""
for arg in "$@"; do
  case "$arg" in
    --drop) drop=true ;;
    *) prefix="$arg" ;;
  esac
done

# A prefix is a plain identifier fragment: it ends up in a regular expression and a SQL string.
if [[ ! "$prefix" =~ ^[A-Za-z0-9_]*$ ]]; then
  echo "clean-dbs: the prefix may contain only letters, digits and _" >&2
  exit 2
fi

psql_db() { docker exec -i "$PG_CONTAINER" psql -U postgres -v ON_ERROR_STOP=1 -q -tA "$@"; }

names="$(psql_db -c "select datname from pg_database
  where datistemplate = false
    and datname ~ '^${prefix}(medusa_http_go_|medusa_diff_go|gen_go\$|rec_|medusa_http_rec)'
  order by 1")"

count=0
[ -n "$names" ] && count="$(printf '%s\n' "$names" | wc -l | tr -d ' ')"
if [ "$count" -eq 0 ]; then
  echo "no databases to drop"
  exit 0
fi

if [ "$drop" != true ]; then
  printf '%s\n' "$names"
  echo "-- $count database(s); run with --drop to remove them" >&2
  exit 0
fi

printf '%s\n' "$names" | sed 's/.*/drop database if exists "&" with (force);/' | psql_db >/dev/null
echo "dropped $count database(s)"
