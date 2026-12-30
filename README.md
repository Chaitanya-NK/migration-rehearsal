# Migration Rehearsal

**See what a PostgreSQL migration blocks before your users do.**

A migration can be correct and still take your site down: while it changes a table, every request to that table waits. Migration Rehearsal runs your migration on a throwaway database, sends traffic to it at the same time, and measures who has to wait and for how long. If the migration is dangerous, it writes a safer version, rehearses that too, and compares the two.

[![The report of a dangerous migration: reads and writes on the table orders waited for 13.8 seconds, and the safer version needed 42 milliseconds.](docs/images/report.png)](docs/images/demo.mp4)

**[Open a sample report](https://rehearsal.chaitanya-nk.com/sample)** (no account needed) or **[watch the demo](docs/images/demo.mp4)** (one minute, no sound)

## What it does

- **Measures instead of guessing.** It fills the tables with up to 5 million generated rows, sends reads and writes, and watches every lock.
- **Finds the wait that nobody expects.** Even a change of a few milliseconds stops everyone if [a slow query](docs/test-conditions.md) is in its way.
- **Never needs your data.** You give it a schema, and [the sizes of your tables](docs/test-conditions.md) if you like. It makes up the rows.
- **Writes safer migrations.** For example, it changes rows in small groups, and builds indexes without stopping writes. Then it rehearses its own version, and shows both side by side.
- **Checks pull requests.** It finds new migrations in a GitHub repository, rehearses them, and shows the verdict next to your other checks.
- **Works for a team.** Projects, roles, invitations, emails, API tokens and an audit log are included.

It knows PostgreSQL 14 to 17.

![The original migration next to the safer version: 13.8 seconds against 42 milliseconds.](docs/images/compare.png)

## Try it

You need Docker, Go 1.27, Node 22.22.2 or newer and pnpm. You do not need an account at GitHub or AWS.

```bash
git clone https://github.com/Chaitanya-NK/migration-rehearsal.git
cd migration-rehearsal
cp .env.example .env
set -a; source .env; set +a
make setup
make dev
```

Open http://localhost:5173 and choose **Continue as local developer**. The repository has a [schema](test/scenarios/shop/schema.sql) and a [dangerous migration](test/scenarios/shop/add_column.sql) to start with. Choose 1M rows, and **Run in one transaction**.

Or stay in the terminal. This needs only Docker and Go:

```bash
go run ./cmd/rehearse run --schema test/scenarios/shop/schema.sql --one-transaction --safer test/scenarios/shop/add_column.sql
```

Add `--slow-query 10s` to see what happens while somebody else runs a slow report.

## What it cannot tell you

A rehearsal is an estimate. Your production has other hardware, other data and other traffic, so the times will differ. What it does show reliably is which statements stop whom, and whether that grows with the table.

It does not support migrations that need superuser rights or extensions that the official PostgreSQL image does not have.

## Guides

| I want to                             | Read                                                                                                             |
| ------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| Sign in with GitHub                   | [Sign in with GitHub](docs/github-sign-in.md)                                                                    |
| Check the migrations in pull requests | [Checks on pull requests](docs/github-pull-requests.md)                                                          |
| Use it in my own CI                   | [API tokens](docs/api-tokens.md)                                                                                 |
| Run it for my team                    | [The server](docs/server.md), [secrets](docs/secrets.md), [emails](docs/email.md) and [backups](docs/backups.md) |
| Make a rehearsal more like production | [Test conditions](docs/test-conditions.md)                                                                       |
| Change a setting                      | [Settings](docs/settings.md)                                                                                     |
| Check commits and deploy with Jenkins | [Jenkins](docs/jenkins.md)                                                                                       |
| Change the code                       | [Contributing](CONTRIBUTING.md)                                                                                  |

**Let in only people you trust.** The tool runs their SQL. It does so in sandboxes without a network and without superuser rights, but read [Security](SECURITY.md) first.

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

## License

[MIT](LICENSE). The screens use [Kinetic UI](https://kinetic-ui.chaitanya-nk.com/).
