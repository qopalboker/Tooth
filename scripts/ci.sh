#!/usr/bin/env bash
set -euo pipefail

case "${1:-}" in
  frontend)
    export NEXT_TELEMETRY_DISABLED=1
    npm ci --no-audit --no-fund
    npm run lint
    npm run typecheck
    npm test
    npm run build
    ;;
  backend)
    cd apps/api
    export GOTOOLCHAIN=local
    unformatted="$(gofmt -l cmd internal)"
    if [[ -n "$unformatted" ]]; then
      printf 'Go source needs formatting:\n%s\n' "$unformatted" >&2
      exit 1
    fi
    go mod verify
    go test -mod=readonly ./...
    go test -mod=readonly -tags foundationdev ./...
    go vet -mod=readonly -tags foundationdev ./...
    go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 -tags foundationdev ./...
    ;;
  compose)
    project="${BITA_CI_PROJECT:-foundation-ci}"
    docker compose -p "$project" config --quiet
    docker compose -p "$project" up --build --wait --wait-timeout 160
    node scripts/smoke-compose.mjs --project "$project" --port "${BITA_DEV_PORT:-8080}"
    migration_retry="$(docker compose -p "$project" exec -T api /app/bita-db up)"
    if [[ "$migration_retry" != "applied 0 migration(s)" ]]; then
      printf 'Migration replay produced an unexpected result: %s\n' "$migration_retry" >&2
      exit 1
    fi
    ;;
  required)
    for result in "${CI_FRONTEND_RESULT:-missing}" "${CI_BACKEND_RESULT:-missing}" "${CI_COMPOSE_RESULT:-missing}"; do
      if [[ "$result" != success ]]; then
        printf 'Foundation check blocked by result: %s\n' "$result" >&2
        exit 1
      fi
    done
    ;;
  *)
    printf 'Usage: bash scripts/ci.sh {frontend|backend|compose|required}\n' >&2
    exit 2
    ;;
esac
