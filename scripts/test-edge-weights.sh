#!/usr/bin/env bash
# Integration tests for edge weight ingestion: starts a throwaway Postgres and
# PostgREST in Docker with Supabase's roles, applies the migrations in
# supabase/migrations, and runs the Go tests tagged `integration`.
#
#   ./scripts/test-edge-weights.sh              # run, then remove the containers
#   KEEP=1 ./scripts/test-edge-weights.sh       # leave them running (REST API on :54330)
#   ./scripts/test-edge-weights.sh -run Ingest  # extra args go to `go test`
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
NAME=edge-weights-test
PG_PORT="${PG_PORT:-54329}"
REST_PORT="${REST_PORT:-54330}"
JWT_SECRET="edge-weights-integration-test-secret-0123456789"

cleanup() {
  docker rm -f "$NAME-db" "$NAME-rest" >/dev/null 2>&1 || true
  docker network rm "$NAME" >/dev/null 2>&1 || true
}
cleanup
[[ -n "${KEEP:-}" ]] || trap cleanup EXIT

wait_for() { # description, command...
  local what="$1"; shift
  for _ in $(seq 1 60); do
    if "$@" >/dev/null 2>&1; then return 0; fi
    sleep 0.5
  done
  echo "✗ timed out waiting for $what" >&2
  return 1
}

docker network create "$NAME" >/dev/null
docker run -d --name "$NAME-db" --network "$NAME" -e POSTGRES_PASSWORD=postgres \
  -p "127.0.0.1:$PG_PORT:5432" postgres:17-alpine >/dev/null
# -h 127.0.0.1: the image's init server only listens on the socket, so this
# waits for the real server.
wait_for "Postgres" docker exec "$NAME-db" pg_isready -h 127.0.0.1 -U postgres

psql() { docker exec -i "$NAME-db" psql -q -v ON_ERROR_STOP=1 -U postgres -d postgres "$@"; }
psql < "$REPO_ROOT/scripts/testdata/supabase-roles.sql"
for f in "$REPO_ROOT"/supabase/migrations/*.sql; do
  echo "→ applying $(basename "$f")"
  psql < "$f"
done

docker run -d --name "$NAME-rest" --network "$NAME" -p "127.0.0.1:$REST_PORT:3000" \
  -e PGRST_DB_URI="postgres://authenticator:authenticator@$NAME-db:5432/postgres" \
  -e PGRST_DB_SCHEMAS=public -e PGRST_DB_ANON_ROLE=anon -e PGRST_JWT_SECRET="$JWT_SECRET" \
  postgrest/postgrest:v12.2.3 >/dev/null
wait_for "PostgREST" curl -sf "http://127.0.0.1:$REST_PORT/"

cd "$REPO_ROOT/apps/authoritative"
EDGEWEIGHTS_TEST_REST_URL="http://127.0.0.1:$REST_PORT" \
EDGEWEIGHTS_TEST_JWT_SECRET="$JWT_SECRET" \
  go test -tags integration -count=1 -race ./internal/edgeweights/... ./internal/ingest/... "$@"
