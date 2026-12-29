# Jenkins

Jenkins runs on your own machine, in its own containers. There are two pipelines:

| Pipeline       | When                         | What                                                                                        |
| -------------- | ---------------------------- | ------------------------------------------------------------------------------------------- |
| **CI**         | Every commit on every branch | All checks. GitHub shows the result next to the commit.                                     |
| **Production** | When you start it            | All checks on `main`, new images, your approval, the deployment and a test of the live site |

If a new version does not work, **Production** puts the version before back by itself.

## What a commit must pass

1. Style, unit tests with the race detector, and a build of all Go programs
2. Style, types, tests and a build of the console
3. Shell scripts and Terraform files
4. No secret anywhere in the Git history
5. The generated code is up to date
6. No known vulnerability in our libraries
7. Real rehearsals, against real databases. If up to three of them fail, those run once more, because they measure times and a busy machine is slow.
8. The images build, and have no critical vulnerability with a fix

Each one is a command of `scripts/ci.sh`, so you can run it without Jenkins too: `scripts/ci.sh go`.

## Every day

```bash
make jenkins         # start it, or apply new settings
make jenkins-stop    # stop it, and keep its data
```

It is at <http://jenkins.localhost:18081>, with the user `admin`. Both pipelines are in the folder **Migration Rehearsal**. For the view of Blue Ocean, choose **Open Blue Ocean** on the left, or go to <http://jenkins.localhost:18081/blue>. Jenkins asks GitHub for new commits every minute, because GitHub cannot call your machine. If you push several commits together, it checks the last one.

To deploy, open **Production → Build with Parameters** and choose the kind of version. When all checks have passed, it waits up to a day for you to press **Deploy**. To go back to an older version, start it with that version in `EXISTING`.

**While your machine is off, nothing is checked.**

## Set it up

### 1. Make the secret

`infra/dev` has a separate secret for Jenkins, `rehearsal/ci`. An administrator runs `terraform apply` there once.

### 2. Create a token for Jenkins

Create a [classic token](https://github.com/settings/tokens/new?scopes=repo,write:packages&description=rehearsal-jenkins) with `repo` and `write:packages`. The registry of GitHub does not accept the newer kind.

### 3. Type in the secrets

```bash
make jenkins-secrets
make jenkins
```

The first start downloads several GB and takes a while.

## Good to know

- **It needs about 4 GB of memory** while it checks something.
- All settings are in `deploy/jenkins`. Jenkins forgets what you change in the browser.
- The builds have a Docker engine of their own, so they cannot touch your other containers.
- **Whoever can push a branch can use the secrets of Jenkins**, because a branch brings its own pipeline. It ignores forks. Give write access only to people whom you would let deploy.
- The plugins get their newest versions when the image is built. To update them: `docker compose -f deploy/jenkins/compose.yaml build --pull --no-cache controller`, then `make jenkins`.
