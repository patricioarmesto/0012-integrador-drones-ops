#!/usr/bin/env bash
# Corre todos los tests de Go, incluidos los que necesitan Postgres. Levanta uno
# descartable con la misma imagen y los mismos .sql que el compose, así los tests
# no ensucian los datos de la demo. Van de a un paquete (-p 1) porque comparten base.
# Sin este script, `go test ./...` los saltea.
set -euo pipefail
cd "$(dirname "$0")/.."
id=$(docker run -d --rm -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=ops \
  -v "$PWD/db:/docker-entrypoint-initdb.d:ro" -p 127.0.0.1::5432 postgres:16-alpine)
trap 'docker stop "$id" >/dev/null' EXIT
until docker exec "$id" pg_isready -q -h 127.0.0.1 -U postgres -d ops; do sleep 0.3; done
TEST_PG=$(docker port "$id" 5432/tcp | head -1) go test -count=1 -p 1 "$@" ./...
