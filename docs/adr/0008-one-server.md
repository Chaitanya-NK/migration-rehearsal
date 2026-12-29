# 0008. Run production on one server with Docker Compose

Status: accepted, 27 December 2026

## Context

Every rehearsal starts its own PostgreSQL, so production needs a Docker engine. That rules out hosts for functions, such as Vercel, and also ECS with Fargate. RDS costs more than this product is worth to one person. We first tried a free server at Oracle, but there was never one available.

## Decision

One EC2 server runs everything with Docker Compose, also the database. It is a `t4g.small`, which AWS gives away until the end of 2027. Only `infra/prod` knows about EC2: the images run on any Arm server, and the scripts need only SSH.

[Jenkins](0009-jenkins.md) builds and deploys from the laptop of the maintainer, so GitHub cannot log in to the server.

The server gets its access to AWS from its role. The role can read its secret, add and read backups, and send emails, and only from the address of the server.

## Consequences

- If the server is gone, a new one needs about an hour: set it up, deploy, and restore the backup of last night.
- We can lose up to a day of rehearsals.
- A deployment stops the site for a few seconds.
- The worker controls the Docker engine, and with it the server. So the SQL of users runs only in sandboxes, which have no network, no superuser and fixed limits.
- The server has 2 GB of memory. One rehearsal runs at a time, and its database gets 1 GB.
- When the free offer ends, the server costs money, or we move it.
- A second worker on another machine would need a shared folder for the sockets, or a change in how we reach a sandbox.
