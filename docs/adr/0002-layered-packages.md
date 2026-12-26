# 0002. Keep the product separate from its tools

Status: accepted, 25 December 2026

## Context

Rules about rehearsals should be testable without Docker, a database or HTTP.

## Decision

Use four layers: `domain`, `app`, `adapters` and `transport`. Dependencies point towards `domain`. Only `cmd` connects adapters to use cases. `depguard` enforces this.

## Consequences

- Domain and use-case tests run in milliseconds.
- Replacing S3 with a local folder changes one adapter.
- A simple read needs a few more files than it would in a flat design.
