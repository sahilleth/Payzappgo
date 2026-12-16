# Reference parity

Episode 01 inspected at e72c8be. Later rows use branch history for inventory only.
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
| ep02 | Double-entry ledger and migrations | Pending |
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
