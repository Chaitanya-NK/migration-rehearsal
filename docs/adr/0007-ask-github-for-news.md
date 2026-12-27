# 0007. Ask GitHub for news instead of waiting for webhooks

Status: accepted, 27 December 2026

## Context

We want to rehearse the migrations of pull requests. GitHub can call us with a webhook, but only at a public address. Today the product runs on a laptop, and later perhaps on one small server.

## Decision

The worker asks GitHub every 30 seconds for the open pull requests of each connected repository. It remembers the last commit of each, so it reads the files only once.

The checks are rows in our own database. A row says what GitHub knows, and a query finds the rows that have news. If GitHub is down, we try again.

## Consequences

- It works without a public address, a tunnel or a webhook secret.
- A check can start up to 30 seconds late.
- One look costs one request. GitHub allows an app 5000 requests per hour for each installation, which is enough for about 40 repositories.
- A webhook can come later, as a faster way to ask for the same look.
