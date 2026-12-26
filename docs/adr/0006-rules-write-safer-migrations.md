# 0006. Rules write the safer version, and a rehearsal proves it

Status: accepted, 26 December 2026

## Context

Most dangerous migrations have a well-known safer form, such as `CREATE INDEX CONCURRENTLY`. To write that form, we must understand SQL properly. Searching the text for keywords breaks on quoted names, comments and functions.

## Decision

- Fixed rules rewrite one statement at a time, in ways that the PostgreSQL manual describes.
- `sqlc-dev/oliphant` parses the SQL. It follows PostgreSQL's own grammar in plain Go, so our programs still need no C compiler and run in an empty image.
- The rules may be wrong for a special case. The safer version is therefore only a suggestion until it has been rehearsed on the same data.
- When a safe form needs a change in the application, as with a renamed column, we give advice and write no SQL.

## Consequences

- An integration test runs both versions and compares every column, constraint, index and row that they leave behind.
- The safer version is not one transaction. If it stops halfway, the earlier statements stay.
- A change of a column's type becomes a new column, a trigger and a swap. We do this only if nothing but checks and plain indexes uses the column. Otherwise, we give advice.
- The same parser gives hints while somebody writes a migration. They need no database, so they only say what may happen.
