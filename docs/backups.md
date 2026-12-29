# Backups

A backup is a copy of the whole database: accounts, teams, projects, rehearsals and reports. It goes to a private bucket in S3.

## Every day

```bash
make backup                                  # save one
make backups                                 # show them
make restore                                 # go back to the newest
make restore BACKUP=2026-12-27T10:46:05Z     # go back to another one
```

Stop `make dev` before you restore. Your current database is not lost: it stays under another name, and the command tells you which.

After a restore, everything is as it was at that time. **An API token that you revoked since then works again**, and so does a person whom you removed from a team. Do both again.

On the [server](server.md), a backup runs every night and before every new version. It goes to a bucket of its own.

## Set it up

`infra/dev` makes the bucket. Then set its name in `.env`, next to the settings from [secrets](secrets.md):

```bash
BACKUP_BUCKET=$(terraform -chdir=infra/dev output -raw backup_bucket)
```

## How long they stay

The newest backup never goes away, and neither do the seven before it. All others are deleted 30 days after a newer one took their place. So if nobody makes backups for months, the last ones are still there.

## Safety

- A backup holds email addresses and the hashes of API tokens and sessions. Nobody but your own AWS account can read the bucket, and S3 encrypts it.
- The `RehearsalDev` role can add and read backups, but cannot delete any.
- `make backup` uploads only when `pg_dump` has finished without an error. S3 checks that the file arrived complete, and we check it again before we restore it.
- The secrets are not in the backup. They stay in Secrets Manager.
