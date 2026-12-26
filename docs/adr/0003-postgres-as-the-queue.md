# 0003. Use PostgreSQL as the job queue

Status: accepted, 25 December 2026

## Context

A rehearsal and its job must be created together or not at all. Volume is low, because each job takes minutes.

## Decision

Store jobs in PostgreSQL and claim them with `FOR UPDATE SKIP LOCKED`, a lease and a retry limit.

## Consequences

- One transaction creates both the run and its job.
- There is no Redis or SQS to run.
- If job volume ever grows a lot, the queue sits behind an interface and can move.
