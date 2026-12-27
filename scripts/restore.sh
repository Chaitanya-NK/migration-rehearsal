#!/usr/bin/env bash
# Puts a backup in the place of your local database. It keeps the database that you
# have now under another name, so you can always go back.
set -euo pipefail
cd "$(dirname "$0")/.."

backup="${1:-latest}"
compose=(docker compose -f deploy/compose/compose.dev.yaml)
new="restore_$$"
old="before_restore_$(date -u +%Y%m%d_%H%M%S)"
pg() { "${compose[@]}" exec -T postgres "$@"; }
sql() { pg psql -U rehearsal -d "$1" -v ON_ERROR_STOP=1 -Atqc "$2" </dev/null; }

"${compose[@]}" up --detach --wait postgres 2>/dev/null
"${compose[@]}" stop api 2>/dev/null
if [ "$(sql postgres "SELECT count(*) FROM pg_stat_activity WHERE datname = 'rehearsal'")" != 0 ]; then
  echo "Something still uses the database. Stop \"make dev\" with Ctrl+C, and try again." >&2
  exit 1
fi

trap 'pg dropdb -U rehearsal --if-exists "$new" </dev/null >/dev/null 2>&1 || true' EXIT
pg createdb -U rehearsal "$new" </dev/null
bin/backup restore "$backup" -- "${compose[@]}" exec -T postgres \
  pg_restore -U rehearsal --no-owner --exit-on-error --single-transaction -d "$new"
version="$(sql "$new" "SELECT max(version_id) FROM goose_db_version WHERE is_applied")"

# Both names change together, or none does.
sql postgres "BEGIN; ALTER DATABASE rehearsal RENAME TO $old; ALTER DATABASE $new RENAME TO rehearsal; COMMIT"

echo "The database is back at migration $version. \"make dev\" applies the newer ones."
echo "The one from before is now called $old. When you no longer need it:"
echo "  ${compose[*]} exec postgres dropdb -U rehearsal $old"
