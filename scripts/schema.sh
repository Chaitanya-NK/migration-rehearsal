#!/usr/bin/env bash
# Writes the schema that the migrations on main make. It never looks at your own
# database, which may be ahead of main. With a token, it uploads the schema too.
set -euo pipefail
cd "$(dirname "$0")/.."

project="${PROJECT:-rehearsal}"
compose=(docker compose -f deploy/compose/compose.dev.yaml)
port="${DB_PORT:-55432}"
database="schema_$$"
work="$(mktemp -d)"
cleanup() {
  git worktree remove --force "$work/main" 2>/dev/null || true
  "${compose[@]}" exec -T postgres dropdb -U rehearsal --if-exists "$database" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

git fetch --quiet origin main || echo "GitHub does not answer, so this uses main as you fetched it last."
git worktree add --quiet --detach "$work/main" origin/main
"${compose[@]}" up --detach --wait postgres 2>/dev/null
"${compose[@]}" exec -T postgres createdb -U rehearsal "$database"
(cd "$work/main" && DATABASE_URL="postgres://rehearsal:rehearsal@localhost:$port/$database?sslmode=disable" LOG_LEVEL=warn go run ./cmd/migrate)
mkdir -p bin
"${compose[@]}" exec -T postgres pg_dump -U rehearsal --schema-only --no-owner "$database" > bin/schema.sql
echo "bin/schema.sql has the schema of $(git log -1 --format='%h, %s' origin/main)"

if [ -n "${REHEARSAL_TOKEN:-}" ]; then
  go run ./cmd/rehearse schema --project "$project" bin/schema.sql
else
  echo "To upload it, add REHEARSAL_TOKEN to your secrets. See docs/api-tokens.md."
fi
