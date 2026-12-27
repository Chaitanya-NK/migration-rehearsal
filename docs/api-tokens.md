# API tokens and the command line

A token lets a program work for you: your CI, or a script on your laptop.

## Create one

Open **API tokens** in the console, choose **Create token**, and copy the secret. You cannot see it again.

- A token works for you, in the team where you made it. When you leave the team, it stops working.
- It can read, start and cancel rehearsals, and upload schemas. It can never manage people, projects or tokens.
- Owners see and can revoke all tokens of the team. The audit log says which token did what.

Every secret starts with `rhl_`, so tools that look for leaked secrets can find it. If one leaks, revoke it.

## Use it

```bash
export REHEARSAL_URL=http://localhost:18080
export REHEARSAL_TOKEN=rhl_...

# Rehearse one or more files. It fails if they are dangerous.
go run ./cmd/rehearse check --project storefront db/migrations/0042_add_index.sql

# Be stricter
go run ./cmd/rehearse check --project storefront --fail-on risky db/migrations/0042_add_index.sql

# Upload a schema
go run ./cmd/rehearse schema --project storefront schema.sql
```

The commands refuse to send a token to another computer without HTTPS.

Any other program can use the API directly. Send the header `Authorization: Bearer rhl_...`. The contract is in `api/openapi.yaml`.

## The schema of this project

After you merge a migration of Migration Rehearsal itself, run:

```bash
make schema
```

It makes an empty database, runs the migrations of `main` in it, and writes the schema to `bin/schema.sql`. With `REHEARSAL_TOKEN` in your [secrets](secrets.md), it also uploads it to the project `rehearsal`. For another name, use `make schema PROJECT=name`.

It never looks at your development database, which may already have migrations that are not on `main`.
