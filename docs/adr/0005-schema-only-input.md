# 0005. Accept a schema, never production data

Status: accepted, 25 December 2026

## Context

Testing against real rows would be more accurate. It would also mean holding customers' data and database passwords.

## Decision

Accept only a schema dump and generate the rows.

## Consequences

- A leak cannot expose customer data that we never had.
- Generated data differs from production, so every report states its row counts and limits.
