# The server

One Ubuntu server runs everything: the site with HTTPS, the API, the worker and the database. Any provider works, with an Arm processor and at least 4 GB of memory. [ADR 0008](adr/0008-one-server.md) says why.

Run all commands on your own machine, with `.env` loaded.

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

## Set it up

You need a server with Ubuntu 24.04, a public IPv4 address and your SSH key.

### 1. Open the ports

The firewall of your provider must let in TCP 22, 80 and 443 from everywhere. At Oracle: **Networking → Virtual cloud networks →** your network **→ Security → Default Security List → Add Ingress Rules**, with source `0.0.0.0/0`, protocol TCP and destination ports `80,443`. Port 22 is open already.

### 2. Point the address to it

Add an `A` record at your DNS provider, with the name `rehearsal` and the IP address of the server.

### 3. Teach SSH the name

Add this to `~/.ssh/config`:

```
Host rehearsal
  HostName 203.0.113.7
  User ubuntu
  IdentityFile ~/.ssh/rehearsal_oracle
```

`ssh-add ~/.ssh/rehearsal_oracle` asks for the passphrase only once.

### 4. Prepare the server

```bash
make server-setup
```

It installs Docker and the timer for the nightly backup.

### 5. Make the secret, the bucket and the role

This needs an administrator:

```bash
echo 'server_ip = "203.0.113.7"' > infra/prod/terraform.tfvars
cd infra/prod
terraform init
terraform plan    # read it first
terraform apply
```

If the address changes later, change it here too, or the server loses its access to AWS.

### 6. Register a GitHub App for production

Follow [Sign in with GitHub](github-sign-in.md) and [Checks on pull requests](github-pull-requests.md) again, for a second app. In both addresses, use `https://rehearsal.example.com` instead of `http://localhost:5173`.

While the images are private, the server also needs a token to download them. Create a [classic token](https://github.com/settings/tokens/new?scopes=read:packages&description=rehearsal-server) with only `read:packages`.

### 7. Type in the secrets

```bash
make server-secrets    # nothing appears while you paste
make server-key        # the key of the server for AWS
```

Run either of them again whenever you want to replace a value. A new secret reaches the server with the next `make deploy`.

### 8. Deploy

See [Every day](#every-day). The first time, the site needs a minute for its certificate.

## When something is wrong

| What you see                        | What to do                                                                                    |
| ----------------------------------- | --------------------------------------------------------------------------------------------- |
| The site does not open              | `make server-status`. All but `migrate` should be "Up".                                       |
| An error                            | `ssh rehearsal docker logs --tail 50 rehearsal-api-1`, or `rehearsal-worker-1`                |
| No backup from last night           | `ssh rehearsal systemctl status rehearsal-backup`                                             |
| "GitHub does not accept GHCR_TOKEN" | Create a new token, and run `make server-secrets`                                             |
| The server is gone                  | Set up a new one with the steps above, deploy the same version, and restore the newest backup |

## Safety

- Only the ports 22, 80 and 443 are open. You log in with your key, and Ubuntu installs security updates by itself.
- The database has no port, so only our own services can reach it.
- The SQL of users runs in sandboxes without a network, without superuser rights, and with limits for memory, CPU and time.
- The secrets come from AWS when you deploy. Docker keeps them in the settings of the containers, which only an administrator of the server can read.
- The key of the server works only from its own address. It cannot delete backups or change secrets.
- **Whoever can sign in can use your server.** Keep `SIGN_IN_ALLOWED` short.
