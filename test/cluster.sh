#!/bin/bash
set -euo pipefail
: "${TARGET:?}" "${CHECKSUMS:?}"
bin=/usr/lib/postgresql/$PG_VERSION/bin
if [[ $CHECKSUMS == default ]]; then
    docker-entrypoint.sh
else
    flags=()
    if [[ $CHECKSUMS == on ]]; then
        flags+=(--data-checksums)
    elif (( PG_VERSION >= 18 )); then
        flags+=(--no-data-checksums)
    fi
    "$bin/initdb" -D "$PGDATA" -U "$POSTGRES_USER" "${flags[@]}"
    export POSTGRES_DB=postgres
fi

query() {
    "$bin/psql" -h 127.0.0.1 -XAtq -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" "$@"
}
start_cluster() {
    "$bin/pg_ctl" -D "$PGDATA" -w start -o "-c wal_level=logical -c shared_preload_libraries=pg_stat_statements,pgaudit,pg_tle,pg_cron -c cron.database_name=$POSTGRES_DB"
}
start_cluster
test "$(query -c "SELECT count(*) FROM pg_extension WHERE extname='kyber'")" = 0
query -c "CREATE EXTENSION kyber" -c "CREATE EXTENSION vector" \
    -c "CREATE TABLE scores (id integer PRIMARY KEY, points integer)" \
    -c "INSERT INTO scores VALUES (1, 100)"
if [[ $PG_VERSION != "$TARGET" ]]; then
    "$bin/pg_ctl" -D "$PGDATA" -w stop
    if ! PG_VERSION="$TARGET" docker-entrypoint.sh; then
        for log in "$PGDATA"/upgrades/*/pg_upgrade_output.d/*/log/*.log; do
            if [[ -f $log ]]; then
                tail -n 15 "$log"
            fi
        done
        exit 1
    fi
    test "$(<"$PGDATA/backups/data-$PG_VERSION/PG_VERSION")" = "$PG_VERSION"
    bin=/usr/lib/postgresql/$TARGET/bin
    start_cluster
    if [[ $CHECKSUMS == default ]]; then
        test "$(query -c 'SHOW data_checksums')" = off
        test "$(query -c "SELECT count(*) FROM pg_extension WHERE extname IN ('pgsodium','pg_stat_statements')")" = 2
    else
        test "$(query -c 'SHOW data_checksums')" = "$CHECKSUMS"
    fi
else
    for ext in pg_stat_statements pgsodium pg_partman pg_jsonschema pg_hashids pg_tle pgjwt pgaudit pg_repack hypopg; do
        query -c "CREATE EXTENSION IF NOT EXISTS $ext CASCADE"
    done
    query -c 'CREATE EXTENSION pg_cron'
fi
test "$(query -c 'SHOW server_version_num')" -ge "$((TARGET*10000))"
test "$(<"$PGDATA/PG_VERSION")" = "$TARGET"
test "$(query -c 'SELECT points FROM scores WHERE id=1')" = 100
test "$(query -c 'SELECT kyber.version()')" = 0.1.1
test "$(query -c "SELECT '[1,2]'::vector")" = '[1,2]'
read -r subscription epoch < <(query -F ' ' -c "SELECT id, epoch FROM kyber.subscribe(42, 'SELECT id, points FROM scores ORDER BY id')")
seq=$(query -c "SELECT seq FROM kyber.next(42, 0, 10000, $epoch) WHERE body::text LIKE '%100%'")
test -n "$seq"
query -c 'UPDATE scores SET points=250 WHERE id=1'
edits=$(query -c "SELECT body FROM kyber.next(42, $seq, 10000, $epoch)")
echo "$edits"
[[ $edits == *edits* && $edits == *250* ]]
query -c "SELECT kyber.unsubscribe($subscription)"
"$bin/pg_ctl" -D "$PGDATA" -w stop
