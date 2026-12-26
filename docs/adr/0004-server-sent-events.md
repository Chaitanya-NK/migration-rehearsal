# 0004. Stream live runs with Server-Sent Events

Status: accepted, 25 December 2026

## Context

The console shows a run as it happens. Data only flows from the server to the browser.

## Decision

Use Server-Sent Events, backed by rows in `rehearsal_events`. The event ID lets a browser resume after a dropped connection.

## Consequences

- It is plain HTTP, so logging, sign-in and Caddy work as usual.
- The API sets no write timeout, because these responses are long.
- Cancelling a run is a separate POST request.
