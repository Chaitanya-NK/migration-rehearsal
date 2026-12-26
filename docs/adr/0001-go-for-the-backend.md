# 0001. Use Go for the backend

Status: accepted, 25 December 2026

## Context

The core of the product runs many database connections at once and measures them closely. The console needs an API, but the API is not the hard part.

## Decision

Write the API, worker, migration runner and command line in one Go module.

## Consequences

- Goroutines make the traffic generator simple.
- Each service ships as one small static binary.
- The team works in two languages, so types shared with the console are generated from `api/openapi.yaml`.
