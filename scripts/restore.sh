#!/usr/bin/env bash
# Puts a backup in the place of the database. It keeps the database that you have now
# under another name, so you can always go back. "make restore" runs it on your own
# machine, and "make server-restore" on the server.
set -euo pipefail

backup="${1:-latest}"
program="$(dirname "$0")/bin/backup"
[ -x "$program" ] || program="$(dirname "$0")/../bin/backup"
container=rehearsal-postgres-1
new="restore_$$"
old="before_restore_$(date -u +%Y%m%d_%H%M%S)"
pg() { docker exec "$container" "$@"; }
sql() { pg psql -U rehearsal -d "$1" -v ON_ERROR_STOP=1 -Atqc "$2"; }

services="$(docker ps --quiet --filter name=^rehearsal-api-1$ --filter name=^rehearsal-worker-1$)"
if [ -n "$services" ]; then
  # shellcheck disable=SC2086 # one word for each container
  docker stop $services >/dev/null
fi
trap 'pg dropdb -U rehearsal --if-exists "$new" >/dev/null 2>&1 || true
  if [ -n "$services" ] && [ -z "${finished:-}" ]; then docker start $services >/dev/null; fi' EXIT

if [ "$(sql postgres "SELECT count(*) FROM pg_stat_activity WHERE datname = 'rehearsal'")" != 0 ]; then
  echo "Something still uses the database. Stop \"make dev\" with Ctrl+C, and try again." >&2
  exit 1
fi
pg createdb -U rehearsal "$new"
"$program" restore "$backup" -- docker exec -i "$container" \
  pg_restore -U rehearsal --no-owner --exit-on-error --single-transaction -d "$new"
version="$(sql "$new" "SELECT max(version_id) FROM goose_db_version WHERE is_applied")"

# Both names change together, or none does.
sql postgres "BEGIN; ALTER DATABASE rehearsal RENAME TO $old; ALTER DATABASE $new RENAME TO rehearsal; COMMIT"
finished=yes

echo "The database is back at migration $version. The next start applies the newer ones."
echo "The one from before is now called $old. When you no longer need it:"
echo "  docker exec $container dropdb -U rehearsal $old"
