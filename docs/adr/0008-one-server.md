# 0008. Run production on one server with Docker Compose

Status: accepted, 27 December 2026

## Context

Every rehearsal starts its own PostgreSQL, so production needs a Docker engine. That rules out hosts for functions, such as Vercel. ECS and RDS cost more than this product is worth to one person. A free server exists, but its provider may take it away at any time.

## Decision

One Ubuntu server runs everything with Docker Compose. Nothing depends on the provider: the images run on any Arm server, and the scripts need only SSH.

[Jenkins](0009-jenkins.md) builds and deploys from the laptop of the maintainer, so neither GitHub nor AWS can log in to the server.

The server is not at AWS, so it needs a key. The key can only ask for one role, and only from the address of the server. The role can read its secret, add and read backups, and send emails.

## Consequences

- If the server is gone, a new one needs about an hour: set it up, deploy, and restore the backup of last night.
- We can lose up to a day of rehearsals.
- A deployment stops the site for a few seconds.
- The worker controls the Docker engine, and with it the server. So the SQL of users runs only in sandboxes, which have no network, no superuser and fixed limits.
- A second worker on another machine would need a shared folder for the sockets, or a change in how we reach a sandbox.
