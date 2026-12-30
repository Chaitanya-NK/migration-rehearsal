# The server

One small EC2 server runs everything: the site with HTTPS, the API, the worker and the database. [ADR 0008](adr/0008-one-server.md) says why.

Run all commands on your own machine, with `.env` loaded.

## What it costs

| What                          | A month, before tax                                |
| ----------------------------- | -------------------------------------------------- |
| `t4g.small`, 2 cores and 2 GB | free until 31 December 2027, for 750 hours a month |
| The public address            | about $3.65                                        |
| A disk of 20 GB               | about $1.85                                        |
| One secret                    | $0.40                                              |

Backups and emails cost next to nothing. An email comes when the bill of the whole account grows, but nothing stops by itself.

## Every day

New versions come from the pipeline **Production** in [Jenkins](jenkins.md). Without Jenkins, you can still start a version that it has published:

```bash
make deploy VERSION=v0.2.0
make server-status
```

`make deploy` saves a backup first. To go back, deploy the version before. That does not undo changes to the database. If you need that too, restore the backup from before the deployment:

```bash
make server-status                                    # shows the names
make server-restore BACKUP=2026-12-27T10:46:05Z
```

## Make it yours

These files have the names of our own installation. Change them before you set up yours:

| File                         | What                                                                                            |
| ---------------------------- | ----------------------------------------------------------------------------------------------- |
| `deploy/server/prod.env`     | the address of the site, the sender of the emails, the AWS account, the bucket and the registry |
| `infra/dev` and `infra/prod` | the defaults in `variables.tf`, and the bucket for the state in `versions.tf`                   |
| `scripts/ci.sh`              | the registry                                                                                    |
| `Jenkinsfile`                | the site; the repository is in `jenkins/projects.txt` of jenkins-shared-library                 |
| `deploy/server/known_hosts`  | delete it; `make server-trust` makes a new one                                                  |

The domain of the sender must be verified in SES first.

## Set it up

### 1. Your SSH key

```bash
ssh-keygen -t ed25519 -f ~/.ssh/rehearsal_server -C rehearsal-server
```

Put its path into `.env`: `SERVER_KEY=~/.ssh/rehearsal_server`

### 2. Make the server

This needs an administrator. The file `terraform.tfvars` is yours alone, and stays out of Git.

```bash
printf 'ssh_keys = ["%s", "%s"]\nalert_email = "%s"\n' "$(cat ~/.ssh/rehearsal_server.pub)" "$(make -s -C ../jenkins-shared-library key)" you@example.com > infra/prod/terraform.tfvars
cd infra/prod
terraform init
terraform plan    # read it first
terraform apply
```

At the end, it prints the address of the server.

### 3. Point the site to it

Add an `A` record at your DNS provider, with the name `rehearsal` and this address.

### 4. Prepare it

```bash
make server-trust    # who is our server? Commit the file that this makes.
make server-setup    # Docker, and the timer for the nightly backup
```

### 5. Register a GitHub App for production

Follow [Sign in with GitHub](github-sign-in.md) and [Checks on pull requests](github-pull-requests.md) again, for a second app. In both addresses, use `https://rehearsal.example.com` instead of `http://localhost:5173`.

While the images are private, the server also needs a token to download them. Create a [classic token](https://github.com/settings/tokens/new?scopes=read:packages&description=rehearsal-server) with only `read:packages`.

### 6. Type in the secrets

```bash
make server-secrets    # nothing appears while you paste
```

Run it again whenever you want to replace a value. A new secret reaches the server with the next deployment.

### 7. Deploy

Start **Production** in [Jenkins](jenkins.md). The first time, the site needs a minute for its certificate.

## When something is wrong

| What you see                        | What to do                                                                                                                                        |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| The site does not open              | `make server-status`. All but `migrate` should be "Up".                                                                                           |
| An error                            | `make server-logs`                                                                                                                                |
| No backup from last night           | `make server-logs` shows its last lines too                                                                                                       |
| "GitHub does not accept GHCR_TOKEN" | Create a new token, and run `make server-secrets`                                                                                                 |
| Rehearsals became slow              | A `t4g` server saves up computing time while it is idle, and is slow when it has used it up. Wait some hours, or choose a larger `instance_type`. |
| The server is gone                  | Set up a new one with the steps above, deploy the same version, and restore the newest backup                                                     |

## Safety

- Only the ports 22, 80 and 443 are open. You and Jenkins log in with keys, and Ubuntu installs security updates by itself.
- The database has no port, so only our own services can reach it.
- The SQL of users runs in sandboxes without a network, without superuser rights, and with limits for memory, CPU and time.
- The secrets come from AWS when you deploy. Docker keeps them in the settings of the containers, which only an administrator of the server can read.
- The server gets its access to AWS from its role, so no key is stored on it. This access works only from its own address, and cannot delete backups or change secrets.
- **Whoever can sign in can use your server.** Keep `SIGN_IN_ALLOWED` short.
