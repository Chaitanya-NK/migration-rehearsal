# Settings

All programs read their settings from environment variables. On your own machine, they come from `.env`; the [server](server.md) has its own.

| Variable                                             | Default                                                         | Used by                 |
| ---------------------------------------------------- | --------------------------------------------------------------- | ----------------------- |
| `DATABASE_URL`                                       | required                                                        | api, worker, migrate    |
| `APP_ENV`                                            | `development`                                                   | all                     |
| `LOG_LEVEL`                                          | `info`                                                          | all                     |
| `API_ADDR`                                           | `:8080`                                                         | api                     |
| `SHUTDOWN_TIMEOUT`                                   | `15s`                                                           | api                     |
| `WORKER_STALE_AFTER`                                 | `20s`                                                           | api                     |
| `PUBLIC_URL`                                         | `http://localhost:5173`                                         | api, worker             |
| `GITHUB_CLIENT_ID`                                   | none; required in production                                    | api, worker             |
| `GITHUB_CLIENT_SECRET`                               | none; required in production                                    | api                     |
| `GITHUB_PRIVATE_KEY`                                 | none; turns on the checks of pull requests                      | api, worker             |
| `GITHUB_EVERY`                                       | `30s`                                                           | worker                  |
| `SIGN_IN_ALLOWED`                                    | none; GitHub logins, separated by commas                        | api                     |
| `REHEARSAL_URL`                                      | `http://localhost:8080`                                         | rehearse                |
| `REHEARSAL_TOKEN`                                    | none; needed by `check` and `schema`                            | rehearse                |
| `EMAIL_FROM`                                         | none; turns on [emails](email.md)                               | api, worker             |
| `BACKUP_BUCKET`                                      | none; the bucket in S3 for [backups](backups.md)                | backup                  |
| `REHEARSAL_SECRET_ID`                                | none; the secret in AWS with all other settings that are secret | all but rehearse        |
| `REHEARSAL_AWS_REGION`, `REHEARSAL_AWS_ACCOUNT`      | none; needed for secrets, emails and backups                    | all but rehearse        |
| `REHEARSAL_AWS_PROFILE`, `REHEARSAL_AWS_CONFIG_FILE` | none; your own sign-in, or `server-role` on a server at AWS     | secrets, worker, backup |
| `SANDBOX_MEMORY_MB`                                  | `2048`                                                          | worker                  |
| `WORKER_ID`                                          | host name                                                       | worker                  |
| `WORKER_HEARTBEAT_INTERVAL`                          | `5s`                                                            | worker                  |
