#!/bin/sh
set -eu

cd "$(dirname "$0")/../.."
scratch=$(mktemp -d "${TMPDIR:-/tmp}/auction-migration.XXXXXXXX")
project="auction-migration-test-$(printf '%s' "${scratch##*.}" | tr '[:upper:]' '[:lower:]')"
export POSTGRES_DB=auction_migration_test
export POSTGRES_USER=auction_migration_test
POSTGRES_PASSWORD=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
export POSTGRES_PASSWORD

compose() {
    docker compose --file compose.yaml --env-file /dev/null --project-name "$project" "$@"
}

cleanup() {
    result=$?
    if ! compose down --volumes; then
        result=1
    fi
    rm -f "$scratch/empty.sql" "$scratch/reference.sql" "$scratch/actual.sql" "$scratch/v04.sql" "$scratch/v05.sql"
    rmdir "$scratch"
    exit "$result"
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

psql_db() {
    compose exec -T db psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$@"
}

migrate() {
    compose run --rm -T migrate "$@"
}

schema_dump() {
    compose exec -T db pg_dump --schema-only --no-owner --no-privileges \
        --exclude-table=public.schema_migrations --restrict-key=auctionmigrationtest \
        -U "$POSTGRES_USER" -d "$1"
}

compose up -d --wait db
psql_db -d "$POSTGRES_DB" -c 'SHOW server_version'
schema_dump "$POSTGRES_DB" > "$scratch/empty.sql"
psql_db -d "$POSTGRES_DB" -c 'CREATE DATABASE auction_v04_reference'
sed '/^-- v0.5 /,$d' docs/database/schema.sql > "$scratch/v04.sql"
psql_db -d auction_v04_reference < "$scratch/v04.sql"
schema_dump auction_v04_reference > "$scratch/reference.sql"

migrate up 1
migrate version
test "$(psql_db -At -d "$POSTGRES_DB" -c 'SELECT version, dirty FROM public.schema_migrations')" = '1|f'
schema_dump "$POSTGRES_DB" > "$scratch/actual.sql"
diff -u "$scratch/reference.sql" "$scratch/actual.sql"
psql_db -d "$POSTGRES_DB" < backend/migration-tests/schema-smoke.sql

psql_db -d "$POSTGRES_DB" -c 'CREATE DATABASE auction_v05_reference'
sed '/^-- v0.6 /,$d' docs/database/schema.sql > "$scratch/v05.sql"
psql_db -d auction_v05_reference < "$scratch/v05.sql"
migrate up 1
test "$(psql_db -At -d "$POSTGRES_DB" -c 'SELECT version, dirty FROM public.schema_migrations')" = '2|f'
schema_dump auction_v05_reference > "$scratch/reference.sql"
schema_dump "$POSTGRES_DB" > "$scratch/actual.sql"
diff -u "$scratch/reference.sql" "$scratch/actual.sql"
psql_db -d "$POSTGRES_DB" < backend/migration-tests/sessions-smoke.sql

preserved_counts() {
    psql_db -At -d "$POSTGRES_DB" -c 'SELECT
        (SELECT count(*) FROM users),
        (SELECT count(*) FROM sessions),
        (SELECT count(*) FROM listings),
        (SELECT count(*) FROM auctions),
        (SELECT count(*) FROM bids)'
}

before_verification=$(preserved_counts)
test "$before_verification" = '3|2|2|2|2'
psql_db -d "$POSTGRES_DB" -c 'CREATE DATABASE auction_v06_reference'
psql_db -d auction_v06_reference < docs/database/schema.sql
migrate up
migrate up
test "$(psql_db -At -d "$POSTGRES_DB" -c 'SELECT version, dirty FROM public.schema_migrations')" = '3|f'
schema_dump auction_v06_reference > "$scratch/reference.sql"
schema_dump "$POSTGRES_DB" > "$scratch/actual.sql"
diff -u "$scratch/reference.sql" "$scratch/actual.sql"
psql_db -d "$POSTGRES_DB" < backend/migration-tests/verification-smoke.sql

migrate down 1
test "$(psql_db -At -d "$POSTGRES_DB" -c 'SELECT version, dirty FROM public.schema_migrations')" = '2|f'
test "$(psql_db -At -d "$POSTGRES_DB" -c "SELECT to_regclass('public.email_verification_tokens') IS NULL")" = t
test "$(preserved_counts)" = "$before_verification"
schema_dump auction_v05_reference > "$scratch/reference.sql"
schema_dump "$POSTGRES_DB" > "$scratch/actual.sql"
diff -u "$scratch/reference.sql" "$scratch/actual.sql"

migrate down 1
test "$(psql_db -At -d "$POSTGRES_DB" -c 'SELECT version, dirty FROM public.schema_migrations')" = '1|f'
test "$(psql_db -At -d "$POSTGRES_DB" -c "SELECT to_regclass('public.sessions') IS NULL")" = t
test "$(psql_db -At -d "$POSTGRES_DB" -c "SELECT count(*) FROM users WHERE email = 'buyer@example.test'")" = 1
test "$(psql_db -At -d "$POSTGRES_DB" -c 'SELECT count(*) FROM bids')" = 2
schema_dump auction_v04_reference > "$scratch/reference.sql"
schema_dump "$POSTGRES_DB" > "$scratch/actual.sql"
diff -u "$scratch/reference.sql" "$scratch/actual.sql"

psql_db -d "$POSTGRES_DB" -c 'CREATE TABLE public.smoke_sentinel (id integer); INSERT INTO public.smoke_sentinel VALUES (42)'
migrate down 1
test "$(psql_db -At -d "$POSTGRES_DB" -c 'SELECT count(*) FROM public.schema_migrations')" = 0
test "$(psql_db -At -d "$POSTGRES_DB" -c 'SELECT id FROM public.smoke_sentinel')" = 42
psql_db -d "$POSTGRES_DB" -c 'DROP TABLE public.smoke_sentinel'
schema_dump "$POSTGRES_DB" > "$scratch/actual.sql"
diff -u "$scratch/empty.sql" "$scratch/actual.sql"

migrate up 1
psql_db -d "$POSTGRES_DB" < backend/migration-tests/schema-smoke.sql
migrate up 1
psql_db -d "$POSTGRES_DB" < backend/migration-tests/sessions-smoke.sql
migrate up
migrate version
test "$(psql_db -At -d "$POSTGRES_DB" -c 'SELECT version, dirty FROM public.schema_migrations')" = '3|f'
schema_dump auction_v06_reference > "$scratch/reference.sql"
schema_dump "$POSTGRES_DB" > "$scratch/actual.sql"
diff -u "$scratch/reference.sql" "$scratch/actual.sql"
psql_db -d "$POSTGRES_DB" < backend/migration-tests/verification-smoke.sql
printf '%s\n' 'PASS: v0.4, v0.5, and v0.6 match their references and roll back independently.'
