# Reference parity

Episodes 01 and 02 inspected at e72c8be and 28eeb85. Later rows use branch history for inventory only.
Statuses are Implemented, Partial, Pending, Not verified and Not applicable.
Pending indicates work outside the current implementation. Partial means only
some features exist. No later episode has undergone full source or runtime review.

| Reference | Feature | Status |
|---|---|---|
| ep01 | Go module, wallet port 8081, GET /healthz, signal drain | Implemented |
| ep01 | PostgreSQL 17, named volume, port, health check | Implemented |
| ep01 | Compose Redis | Pending |
| ep01 | Compose JetStream | Pending |
| ep01 | Original module path and fixed container name | Not applicable |
| Local additions | Readiness, validated settings, pgx pool, tests | Implemented |
| ep02 | Account ownership, UUID journals, directed entries, currency keys | Implemented |
| ep02 | Journal balancing, append-only history and derived balances | Implemented |
| ep02 | Versioned up, one-step down and version reporting | Implemented |
| ep02 | CLI scaffold target migrate-new | Pending |
| ep02 | Separate wallet, auth and transfer databases at Compose initialization | Pending |
| ep02 | Multi-currency journals balanced per currency | Partial |
| Local additions | Sealed posting, exact reversals, overdraft guards and isolated SQL suite | Implemented |
| ep03 | SQL generation and ledger persistence | Partial |
| ep04 | Shared configuration, logging, middleware and errors | Partial |
| ep05 | Wallet API, deposits and pagination | Pending |
| ep06 | Concurrent transfers and lock ordering | Pending |
| ep07 | Idempotency and Redis | Pending |
| ep08 | Authentication and token rotation | Pending |
| ep09 | Wallet gRPC and contracts | Pending |
| ep10 | Gateway, ownership and rate limits | Pending |
| ep11 | JetStream, outbox and durable consumption | Pending |
| ep12 | Transfer sagas, holds and compensation | Pending |
| ep13 | Notifications, retry and dead letters | Pending |
| ep14 | Tracing, metrics and dashboards | Pending |
| ep15 | Integration, invariant, race, fuzz and load tests | Partial |
| ep16 | Container builds, CI, probes and migrations | Partial |
| ep17 | Signed webhooks, delivery history and replay | Pending |
| ep18 | FX quotes, rounding and fees | Pending |
| ep19 | Risk controls and review | Pending |
| ep20 | Reconciliation, statements and scheduled reports | Pending |
| ep21 | mTLS, database roles, audit and security scans | Pending |
| ep22 | Profiling, benchmarks and performance | Pending |
| ep23 | Kubernetes, Helm and autoscaling | Pending |
| ep24 | Chaos exercises and ledger invariants | Pending |

## Episode 02 comparison

The e72c8be to 28eeb85 diff adds up/down migrations under db/wallet,
a Makefile invoking migrate, and a Compose initialization script for three
databases. Its transactions are immediately journal records. Deferred constraint
triggers check for entries and equal debit and credit sums grouped by currency
at commit. Update/delete guards protect transactions and entries, but a later
balanced pair can still be inserted. The reference uses positive bigint amounts,
a three-uppercase-letter check, account currency foreign keys, explicit normal
sides, owner and entry foreign-key indexes and a derived bigint balance view.

PayzappGo uses the existing wallet database and public schema. Only INR or USD
is accepted and a header fixes one currency. A draft may persist. Posting checks
balance immediately and seals the journal. Account kind determines normal side.
See DECISIONS.md for the integer representation and migration rationale.
No reference branch or data was changed.
