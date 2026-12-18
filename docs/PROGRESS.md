# Implementation progress

Episode topics are provisional planning labels. Each chunk requires its own user prompt.

| Chunk | Topic | State |
|---|---|---|
| 01 | Wallet process, HTTP probes and PostgreSQL | Complete |
| 02 | Double-entry ledger and migrations | Complete |
| 03 | SQL generation and ledger persistence | Complete |
| 04 | Shared configuration, logging, middleware and errors | Complete |
| 05 | Wallet API, deposits and pagination | Complete |
| 06 | Concurrent transfers and lock ordering | Complete |
| 07 | Idempotency and Redis | Complete |
| 08 | Authentication and token rotation | Complete |
| 09 | Auth and wallet gRPC and versioned contracts | Complete |
| 10 | Gateway, ownership and rate limits | Complete |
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

## Chunk 02 verification, 2026-12-16

PostgreSQL 17.12, version 1 clean. Forward migration applied to development
with empty ledger tables. Disposable databases passed repeated up, status,
guarded rollback, reapplication, synthetic funding, movement and reversal,
rejected writes, overflow, USD normal sides and three lock contention cases.
Go tidy, verify, fmt, vet, build, unit and race checks passed. make check,
test-integration, test-ledger, race-enabled ledger tests and Compose config
passed. Wallet health and readiness returned 200 and SIGTERM exited cleanly.
Await Chunk 03 instructions.

## Chunk 02 remaining limitations

Future chunk assignments below are provisional.

### Current Chunk Blockers

None.

### Deferred Roadmap Features

| Chunk | Feature |
|---|---|
| 03 | sqlc-generated ledger persistence |
| 05 | Wallet business endpoints and deposits |
| 07 | Request idempotency |
| 08 | Authentication implemented. See verification below |
| 10 | Gateway authorization implemented. Wallet independently verifies subjects |
| 12 | Holds and pending transfer settlement |
| 18 | FX and multi-currency accounting |
| 20 | Automated reconciliation |

### Deferred Verification

| Chunk | Unverified test | Why deferral is acceptable |
|---|---|---|
| 06 | Contention at stronger isolation levels | Resolved in Chunk 06. TestTransferConcurrentSerialization forced 40001 and verified one posting. |
| 15 | Sustained concurrent spending under load | Direct SQL races covered competing spends and both entry/posting orders. Sustained workload tests need the later business endpoints. |
| 22 | Production-scale posting and balance benchmarks | The sandbox has no throughput claim. Representative workload and profiling data will support performance decisions. |

### Known Technical Debt

- The local database uses a privileged bootstrap role capable of bypassing
  triggers. Separate runtime, migration and test privileges before shared use
  (Chunk 21).
- Posting scans account history and updates revision counters. Long histories
  and busy accounts may increase latency and write contention. Profile both
  costs in Chunk 22 and address measured bottlenecks while preserving atomicity.

## Chunk 03 verification, 2026-12-16

Completed sqlc generation, exact mapping, store operations and bounded retries.
Go tidy, verify, fmt, vet, build, uncached tests and race tests passed. make check,
sqlc-generate, two sqlc-check runs, test-integration, test-ledger, race-enabled
test-store, Compose validation and migration checks passed. The separate lock
observer confirmed one real 40001 and successful whole-transaction replay.
Development advanced from clean version 1 to clean version 2 with zero ledger
records. Both probes returned 200 after waiting for startup. SIGTERM exited cleanly.
See [limitations](LIMITATIONS.md) for the current four-category register.
Await Chunk 04 instructions.

## Chunk 04 verification, 2026-12-16

Shared configuration, correlated logging, middleware, errors and lifecycle
implemented. Go module checks, formatting, vet, build, uncached tests and
race tests passed. make check, sqlc-check, test-integration, test-ledger,
test-store, migrate-status and Compose validation passed. Race-enabled
PostgreSQL and ledger runs passed. Development stayed at clean version 2
with zero accounts, transactions and entries before and after.

The executable returned JSON 404 and 405 with correlated IDs and baseline
headers. With a disposable database on a stable port, readiness recovered
200/503/200. Liveness stayed available. SIGTERM drained an active readiness
request with 503 and exited cleanly. No sensitive test markers appeared in
the JSON logs. See PLATFORM.md and LIMITATIONS.md.

## Chunk 05 verification — 2026-12-16

Implemented the six opt-in routes in WALLET.md. Go build, vet, unit and race
tests, make check, sqlc-check, test-integration, test-ledger, test-store,
test-wallet and smoke-wallet passed. Swagger CLI 4.0.4 validated the contract.
The isolated executable run produced balanced INR journals of 10000 and 250
and a posted balance of 10250. Readiness recovered after a database restart.
Development stayed at clean migration 2 with zero accounts, journals and
entries. The Episode 05 branch revision discrepancy is in REFERENCE_PARITY.md.

## Chunk 06 verification

Verified ep06 at 99d60ba. Go checks, sqlc verification, PostgreSQL regression
suites, race-enabled transfer tests, both compiled HTTP smoke targets and
OpenAPI validation passed. Each 100-call run posted 50 transfers with 50
funds rejections. Real 40P01 and 40001 aborts recovered with fresh attempts.
See [TRANSFERS.md](TRANSFERS.md) for scenarios A–H. Migration 2 remained
clean and development retained zero accounts, transactions and entries.

## Chunk 07 verification, 2026-12-17

Verified ep07 at 6f4e9c4. Migration 3 passed isolated up, down and reapply.
Development advanced from clean version 2 to clean version 3 with zero
financial and result rows. Go, race, sqlc, PostgreSQL, Redis, OpenAPI,
Compose and all wallet and transfer regression checks passed. Repeated
100-call tests yielded one original and 99 replays. Two compiled-process
runs exercised cache loss and HTTP response discard. See
[scenario results](IDEMPOTENCY.md). Database connection loss during COMMIT
remains a Chunk 24 exercise.

## Chunk 08 verification, 2026-12-17

Baseline 9a60688, reference ep08 b0bfb00. Both sqlc checks and OpenAPI
validations passed. Go build, vet, unit, race, database integration and
all earlier regression and smoke targets passed. Auth migration 1 passed
isolated rollback and reapplication. Wallet migration 3 remains unchanged.
Both development databases were clean and empty before and after testing.
See [authentication races](AUTHENTICATION.md#verification-evidence) and
[authenticated accounting results](AUTHORIZATION.md#evidence). Only explicit
test fixtures accept synthetic owner headers.

## Chunk 09 verification, 2026-12-18

Baseline fcd37b0 and reference ep09 4fe2802 verified remotely. Both sqlc
checks, Protobuf generation, drift, lint and controlled breaking exercise,
Go build, vet, unit and race suites, earlier regression targets, both
OpenAPI validations and Compose configuration passed. All three isolated
network targets passed (28.79s, 24.89s, 25.24s for TestNetwork). Each
finished with 57 balanced journals and 59 durable receipts. Development
wallet v3 and auth v1 stayed clean with zero test rows. See [RPC evidence](GRPC.md)
and [compatibility policy](PROTOBUF.md). No new migration was required.

## Chunk 10 verification

[Gateway network results](GATEWAY.md#chunk-10-network-evidence) and [quota ownership](RATE_LIMITING.md) cover the development-only gateway. TestGateway passed in 28.15s, 28.48s and 29.11s via the three Make targets. The combined race suite passed in 53.608s with TestGateway 28.07s and TestNetwork 24.18s. All three service binaries reported -race=true. The forced shutdown assertion initially exposed a filtered log field. The reviewed logging allowlist now retains the forced flag and the final tests verified release of blocked work.

Go module, format, vet, build, normal and race tests, make check, both sqlc checks, proto generation, drift, lint and controlled breaking checks passed. Existing integration, ledger, store, wallet, transfer, idempotency, Redis, auth and gRPC targets including smoke and concurrency passed. The PostgreSQL integration and ledger targets now run with -race. All three OpenAPI contracts validated with swagger-cli 4.0.4. Compose configuration passed. Wallet migration 3 and auth migration 1 were clean. Counts in the four wallet and four auth development tables were zero before and after verification. No new migration or dependency.
