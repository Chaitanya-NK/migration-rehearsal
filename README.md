# Migration Rehearsal

Test a PostgreSQL migration before production does. Migration Rehearsal will run it on a throwaway database under simulated traffic, show what it blocks, and try a safer version.

**Status: milestone 3.** `rehearse run` gives a verdict on the command line. The API and its worker do the same in the background. The console is growing screen by screen.

## Start

You need Go 1.27, Node 22.22.2 or newer, pnpm, Docker and golangci-lint 2.

```bash
cp .env.example .env
set -a; source .env; set +a
make setup
make dev
```

Load `.env` again in every new terminal.

Open http://localhost:5173/system. All three parts should say **Working**.

From another terminal:

```bash
go run ./cmd/rehearse status
```

## Commands

Run `make` to list them. The two you will use most are `make check`, which runs what CI runs, and `make generate`, which rebuilds code after a change to `api/openapi.yaml` or `db/queries`.

The database tests run only when `TEST_DATABASE_URL` is set, which `.env` does for you.

## Layout

```
api/                 The API contract; Go and TypeScript are generated from it
cmd/                 api, worker, migrate, rehearse
internal/domain      Product rules, with no I/O
internal/app         Use cases and the interfaces they need
internal/adapters    PostgreSQL today; Docker, S3, SES and GitHub later
internal/transport   HTTP server and Go client
internal/platform    Config, logging, errors, start and stop
db/                  Migrations and queries
web/apps/console     The React console
web/packages         ui (Kinetic UI, Ocean theme), api-client, config
deploy/              Dockerfiles and Compose files
docs/adr             Why things are the way they are
```

## Settings

| Variable | Default | Used by |
| --- | --- | --- |
| `DATABASE_URL` | required | api, worker, migrate |
| `APP_ENV` | `development` | all |
| `LOG_LEVEL` | `info` | all |
| `API_ADDR` | `:8080` | api |
| `SHUTDOWN_TIMEOUT` | `15s` | api |
| `WORKER_STALE_AFTER` | `20s` | api |
| `WORKER_ID` | host name | worker |
| `WORKER_HEARTBEAT_INTERVAL` | `5s` | worker |
