# Implementation progress

Episode topics are provisional planning labels. Each chunk requires its own user prompt.

| Chunk | Topic | State |
|---|---|---|
| 01 | Wallet process, HTTP probes and PostgreSQL | Complete |
| 02 | Double-entry ledger and migrations | Pending |
| 03 | SQL generation and ledger persistence | Pending |
| 04 | Shared configuration, logging, middleware and errors | Pending |
| 05 | Wallet API, deposits and pagination | Pending |
| 06 | Concurrent transfers and lock ordering | Pending |
| 07 | Idempotency and Redis | Pending |
| 08 | Authentication and token rotation | Pending |
| 09 | Wallet gRPC and contracts | Pending |
| 10 | Gateway, ownership and rate limits | Pending |
| 11 | JetStream, outbox and durable consumption | Pending |
| 12 | Transfer sagas, holds and compensation | Pending |
| 13 | Notifications, retry and dead letters | Pending |
| 14 | Tracing, metrics and dashboards | Pending |
| 15 | Integration, invariant, race, fuzz and load tests | Pending |
| 16 | Container builds, CI, probes and migrations | Pending |
| 17 | Signed webhooks, delivery history and replay | Pending |
| 18 | FX quotes, rounding and fees | Pending |
| 19 | Risk controls and review | Pending |
| 20 | Reconciliation, statements and scheduled reports | Pending |
| 21 | mTLS, database roles, audit and security scans | Pending |
| 22 | Profiling, benchmarks and performance | Pending |
| 23 | Kubernetes, Helm and autoscaling | Pending |
| 24 | Chaos exercises and ledger invariants | Pending |

## Chunk 01 verification, 2026-12-16

Passed go mod tidy, module verification, formatting, vet, build, unit and race
tests via Go 1.27.5 and GNU Make 3.81. Compose config, up and ps succeeded
on Docker ARM64 after moving the host mapping from occupied 5432 to 15432.
The tagged PostgreSQL integration test passed. The wallet returned health 200
during the outage and readiness 200 → 503 → 200 across stop and restart.
SIGTERM drained and exited cleanly. PostgreSQL was left healthy.
Redis and NATS intentionally deferred. Await explicit Chunk 02 instructions.
