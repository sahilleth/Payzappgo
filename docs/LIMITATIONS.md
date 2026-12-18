# Engineering limitations

Targets are provisional roadmap assignments. Severity describes impact if
the relevant future use is attempted. Review this register at each chunk.

## Current Chunk Blockers

None identified.

## Deferred Roadmap Features

| Origin | Target | Severity | Status | Feature and evidence |
|---|---|---|---|---|
| 02 | 03 | Medium | Resolved | Generated persistence and store now exercised by TestStore |
| 04 | 10 | Medium | Planned | Origin policy and forwarding trust belong at the gateway. Current probes do not enable CORS |
| 02 | 05 | Medium | Resolved | make smoke-wallet verified six opt-in routes and disabled-mode 404 |
| 03 | 06 | Medium | Resolved | UUID-ordered LockWallet, post-lock Balance and real PostgreSQL contention tests A–H |
| 02 | 07 | High | Resolved | Migration 3 and TestIdempotencyConcurrent produced one journal and 99 replays. Two-process, restart, outage, TTL and discarded-response cases passed |
| 02 | 08 | High | Resolved | make smoke-auth verified JWT subjects, failed spoofing, foreign 404s and replay after rotation |
| 08 | 09 | High | Resolved | TestNetwork checked verified subjects and both replay directions, including 50 HTTP plus 50 RPC calls with one original |
| 02 | 10 | High | Partial | Wallet verifies owners locally. Gateway enforcement remains pending |
| 02 | 12 | Medium | Planned | Holds. Current availability equals posted balance |
| 02 | 18 | Medium | Planned | FX. Each journal has exactly one currency |
| 02 | 20 | Medium | Planned | Scheduled reconciliation. LEDGER.md provides a manual query |

## Deferred Verification

| Origin | Target | Severity | Status | Evidence and reason to defer |
|---|---|---|---|---|
| 04 | 04 | High | Resolved | Disposable PostgreSQL restart produced readiness 200/503/200. In-flight readiness returned 503 on SIGTERM and the process exited cleanly |
| 09 | 15 | Medium | Planned | Mixed requests and Watch drain passed. Sustained saturation and fuzzing need a wider traffic corpus |
| 04 | 15 | Medium | Planned | Concurrent ID and log tests passed. Sustained HTTP load needs representative API traffic |
| 02 | 03 | Medium | Resolved | Repeatable-read contention forced SQLSTATE 40001 and successful retry |
| 03 | 06 | Medium | Resolved | TestTransferDeadlock observed 40P01 once per run, three draft attempts, two balanced commits and no partial writes. TestTransferLockCancellation verified cancellation during a real wait |
| 02 | 15 | Medium | Planned | Two-session SQL and store races cover correctness. Sustained loads need representative business traffic |
| 02 | 22 | Medium | Planned | Production-scale benchmarks need representative history. No throughput guarantee is made |
| 03 | 24 | High | Planned | Network loss at commit is classified conservatively and never replayed. Fault injection needs the chaos harness and request reconciliation |

## Known Technical Debt

| Origin | Target | Severity | Status | Evidence and remediation |
|---|---|---|---|---|
| 09 | 21 | High | Open | Local plaintext trusts the host. Provision mutual authentication, certificate verification and rotation before shared use |
| 09 | 22 | Medium | Open | RPC health samples PostgreSQL every 500 ms. Profile per-process query overhead and recovery lag under load |
| 08 | 10 | High | Open | Fixed 20-login window is shared per process. Smoke admitted 20 and throttled eight. Add distributed abuse controls and review enrollment disclosure |
| 08 | 21 | High | Open | Wallet accepted an issued JWT after logout. Review offline access window, key rotation, event retention and database privileges before shared use |
| 08 | 22 | Medium | Open | Two concurrent Argon2 operations use about 128 MiB of working memory. Profile queueing and peak RSS under sustained load |
| 07 | 22 | Medium | Open | Results grow indefinitely. Measure storage, cache latency and lock contention before designing archives with permanent replay evidence. |
| 03 | 05 | Medium | Resolved | TestWallet posted 100 lines and rejected 101. Complete reads use LIMIT 101 and reject overflow |
| 04 | 22 | Medium | Open | Body limit middleware buffers bounded input and the decoder reads it again. Profile concurrent memory use and share validated bytes if needed |
| 02 | 21 | High | Open | Bootstrap role can bypass triggers. Separate application, migration and test privileges before shared use |
| 02 | 22 | Medium | Open | Posting updates account revisions and aggregates history. Profile contention and optimize measured bottlenecks while retaining atomicity |

The 100-line cap applies to Go store operations. Direct SQL writers can still
create larger journals. Complete reads reject them without truncation.

Chunk 06 bounded tests do not establish sustained throughput. See
[scenario evidence](TRANSFERS.md) and the planned work in Chunks 15, 22 and 24.

The [RPC evidence](GRPC.md) covers synthetic local workloads only. A forced transport close can leave the outcome of a previously submitted write uncertain. Reconcile by reference and original idempotency key.
