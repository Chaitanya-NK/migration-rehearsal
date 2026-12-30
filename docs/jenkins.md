# Jenkins

The **shared Jenkins** on your own machine checks and deploys this project, next to the others: [Chaitanya-NK/jenkins-shared-library](https://github.com/Chaitanya-NK/jenkins-shared-library). That repository has Jenkins itself, its secrets (AWS `jenkins/ci`) and the code of the pipelines. This one has only `Jenkinsfile`, with the list of checks. There are two pipelines:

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

Each one is a command of `scripts/ci.sh`, so you can run it without Jenkins too: `scripts/ci.sh go`. To change the list, change `Jenkinsfile`.

## Releases

Production's stages are **Choose the version → Check and build → Approve → Publish → Deploy → Smoke test → Release**. A release is a tag `vX.Y.Z`, the images `ghcr.io/chaitanya-nk/migration-rehearsal/<service>:vX.Y.Z`, and a GitHub Release with notes grouped from the commit subjects since the version before (`feat:` → Features, `fix:` → Fixes, `!` → Breaking changes).

Each Go program knows which build it is: version, commit, the number of the Production run and when it was built. `/api/v1/system` reports them, and so does the System page of the console.

The **Smoke test** stage (`scripts/smoke.sh`) checks the live site from outside. Each check shows in the **Tests** tab of the run: the exact version, commit and build; the database; response times; the console; sign-in; HTTPS and its certificate; and the security headers. If a check fails, the version before comes back and there is no GitHub Release.

## Every day

In your copy of jenkins-shared-library:

```bash
make up      # start it, or apply new settings
make stop    # stop it, and keep its data
```

It is at <http://jenkins.localhost:18081>, with the user `admin`. Both pipelines are in the folder **Migration Rehearsal**. Jenkins asks GitHub for new commits every minute, because GitHub cannot call your machine. If you push several commits together, it checks the last one.

To deploy, open **Production → Build with Parameters** and choose the kind of version. When all checks have passed, it waits up to a day for you to press **Deploy**. To go back to an older version, start it with that version in `EXISTING`.

**While your machine is off, nothing is checked.**

## Set it up

Follow the README of jenkins-shared-library. If this project's own Jenkins ran before, take over its secrets there, with the same key for the server, so the server needs no change:

```bash
make import FROM=rehearsal/ci
```

Then stop the old Jenkins: `docker compose -p rehearsal-jenkins down`. The secret `rehearsal/ci` in `infra/dev` is no longer read after that.

## Good to know

- **It needs about 4 GB of memory** while it checks something. The shared Jenkins runs one build at a time.
- The builds have a Docker engine of their own, so they cannot touch your other containers.
- **Whoever can push a branch can use the secrets of Jenkins**, because a branch brings its own pipeline. It ignores forks. Give write access only to people whom you would let deploy.
