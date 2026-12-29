# Secrets

Secrets live in AWS Secrets Manager, and not in a file. Each environment has one secret. It is a JSON object with the names and values of environment variables.

| Environment | Secret           | Who can read it                                                                                  |
| ----------- | ---------------- | ------------------------------------------------------------------------------------------------ |
| Development | `rehearsal/dev`  | You, through the `RehearsalDev` role in IAM Identity Center                                      |
| Production  | `rehearsal/prod` | The [server](server.md), through the role `rehearsal-prod`. Only an administrator can change it. |

`.env` only says where the secrets are. It also has the address of the database on your own machine, which nobody else can reach.

## Every day

```bash
set -a; source .env; set +a
make aws-login    # when your session is over, after 8 hours
make dev
```

`make dev` and `make schema` read the secrets when they start. If the network is down, empty `REHEARSAL_SECRET_ID`, and you can still work with the local account.

## Change a secret

```bash
make secrets                                  # the names, never the values
read -rs GITHUB_CLIENT_SECRET && export GITHUB_CLIENT_SECRET
bin/secrets push GITHUB_CLIENT_SECRET         # adds or replaces it
unset GITHUB_CLIENT_SECRET
bin/secrets remove GITHUB_CLIENT_SECRET       # deletes it
```

A variable that already has a value in your terminal wins over the one in AWS. The program says so when that happens.

## Safety

- The program uses its own variables, such as `REHEARSAL_AWS_PROFILE`, and not the usual ones, such as `AWS_PROFILE`. Those may belong to the account of your employer.
- Before it reads anything, it asks AWS which account this is, and stops if it is not `REHEARSAL_AWS_ACCOUNT`.
- There are no access keys. You sign in through your browser, and the access ends after 8 hours.
- Terraform makes the secret, but never sees its value.
- Anybody who can use your terminal can see the values while a program runs, as with every environment variable.

## Create it

Terraform makes the secret and the role. It needs an administrator, so do not use `RehearsalDev` for it:

```bash
cd infra/dev
terraform init
terraform plan    # read it first
terraform apply
```

One secret costs about 0.40 US dollars a month. The role is free.
