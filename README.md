# Migration Rehearsal

Test a PostgreSQL migration before production does. Migration Rehearsal will run it on a throwaway database under simulated traffic, show what it blocks, and try a safer version.

**Status: milestone 5.** People sign in with GitHub, and every team sees only its own rehearsals. A project remembers a schema and its test conditions. You can rehearse a migration from the console or the command line, watch it live, and read a full report. If it is not safe, the tool writes a safer version, rehearses that too, and compares the two. A second run with fewer rows shows how the times grow with the table.

## Start

You need Go 1.27, Node 22.22.2 or newer, pnpm, Docker and golangci-lint 2.

```bash
cp .env.example .env
set -a; source .env; set +a
make setup
make dev
```

Load `.env` again in every new terminal.

Open http://localhost:5173 and choose **Continue as local developer**. On the page **System status**, all three parts should say **Working**.

To sign in with GitHub instead, see [docs/github-sign-in.md](docs/github-sign-in.md). To check the migrations of pull requests, see [docs/github-pull-requests.md](docs/github-pull-requests.md). For your own CI and scripts, see [docs/api-tokens.md](docs/api-tokens.md). Secrets live in AWS: see [docs/secrets.md](docs/secrets.md). Backups go to S3: see [docs/backups.md](docs/backups.md). To run it on a server, see [docs/server.md](docs/server.md). Jenkins checks every commit and deploys: see [docs/jenkins.md](docs/jenkins.md).

From another terminal:

```bash
go run ./cmd/rehearse status
```

## Commands

Run `make` to list them. The two you will use most are `make check`, which runs what CI runs, and `make generate`, which rebuilds code after a change to `api/openapi.yaml` or `db/queries`.

The database tests run only when `TEST_DATABASE_URL` is set, which `.env` does for you.

To rehearse a migration, and a safer version if it needs one (`--risky 500ms` and `--dangerous 3s` change the limits):

```bash
go run ./cmd/rehearse run --schema test/scenarios/shop/schema.sql --one-transaction --safer test/scenarios/shop/add_column.sql
```

## How it runs

![One small server runs the console, the API, PostgreSQL and the worker. Jenkins deploys to it, and it uses S3, SES, Secrets Manager and an IAM role at AWS.](docs/architecture.svg)

[docs/adr](docs/adr) has the reasons for the main decisions.

## Layout

```
api/                 The API contract; Go and TypeScript are generated from it
cmd/                 api, worker, migrate, rehearse, secrets, backup
internal/domain      Product rules, with no I/O
internal/app         Use cases and the interfaces they need
internal/engine      Test data, traffic, locks, verdict and safer versions
internal/adapters    PostgreSQL, Docker, GitHub and AWS
internal/transport   HTTP server and Go client
internal/platform    Config, logging, errors, start and stop
db/                  Migrations and queries
web/apps/console     The React console
web/packages         ui (Kinetic UI, Ocean theme), api-client, config
infra/               Terraform for AWS
deploy/              Dockerfiles, Compose files and the server
scripts/             Helpers for development and the server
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
| `PUBLIC_URL` | `http://localhost:5173` | api, worker |
| `GITHUB_CLIENT_ID` | none; required in production | api, worker |
| `GITHUB_CLIENT_SECRET` | none; required in production | api |
| `GITHUB_PRIVATE_KEY` | none; turns on the checks of pull requests | api, worker |
| `GITHUB_EVERY` | `30s` | worker |
| `SIGN_IN_ALLOWED` | none; GitHub logins, separated by commas | api |
| `REHEARSAL_URL` | `http://localhost:8080` | rehearse |
| `REHEARSAL_TOKEN` | none; needed by `check` and `schema` | rehearse |
| `EMAIL_FROM` | none; turns on [emails](docs/email.md) | api, worker |
| `BACKUP_BUCKET` | none; the bucket in S3 for [backups](docs/backups.md) | backup |
| `REHEARSAL_SECRET_ID` | none; the secret in AWS with all other settings that are secret | all but rehearse |
| `REHEARSAL_AWS_REGION`, `REHEARSAL_AWS_ACCOUNT` | none; needed for secrets, emails and backups | all but rehearse |
| `REHEARSAL_AWS_PROFILE`, `REHEARSAL_AWS_CONFIG_FILE` | none; your own sign-in, or `server-role` on a server at AWS | secrets, worker, backup |
| `SANDBOX_MEMORY_MB` | `2048` | worker |
| `WORKER_ID` | host name | worker |
| `WORKER_HEARTBEAT_INTERVAL` | `5s` | worker |
