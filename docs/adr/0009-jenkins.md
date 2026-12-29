# 0009. Check and deploy with Jenkins on a laptop

Status: accepted, 29 December 2026

## Context

We want a check for every commit, and a separate pipeline for production with an approval. Jenkins needs more memory than the whole product, so on the production server it would double the cost. A build tool there would also bring its own risks next to the data of users.

## Decision

Jenkins runs in containers on the laptop of the maintainer. Its settings, jobs and pipelines are files in this repository. The steps are plain commands in `scripts/ci.sh`, so they do not depend on Jenkins.

The controller runs no builds. One agent does, with a Docker engine of its own. Production images are built once, scanned, and approved. The same images then go to the server.

GitHub Actions stays until Jenkins has proven itself.

## Consequences

- Nothing is checked or deployed while the laptop is off.
- Jenkins asks GitHub every minute, because GitHub cannot reach a laptop.
- Moving Jenkins to a machine of its own needs no change to the pipelines.
- The controller has the key of the server. Whoever can push a branch could use it, so write access means trust.
