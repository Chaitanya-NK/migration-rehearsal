#!/usr/bin/env bash
# Saves a copy of the database in S3. A timer runs it every night, and up.sh runs it
# before every new version.
set -euo pipefail
cd "$(dirname "$0")"
set -a
# shellcheck source=deploy/server/prod.env
source prod.env
set +a
bin/backup create -- docker exec rehearsal-postgres-1 pg_dump -U rehearsal --format=custom --no-owner rehearsal
