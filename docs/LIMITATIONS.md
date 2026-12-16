# Engineering limitations

Targets are provisional roadmap assignments. Severity describes impact if
the relevant future use is attempted. Review this register at each chunk.

## Current Chunk Blockers

None identified.

## Deferred Roadmap Features

| Origin | Target | Severity | Status | Feature and evidence |
|---|---|---|---|---|
| 02 | 03 | Medium | Resolved | Generated persistence and store now exercised by TestStore |
| 02 | 05 | Medium | Planned | Wallet business endpoints. cmd/wallet exposes probes only |
| 03 | 06 | Medium | Planned | Transfer-specific locking and retry policy beyond generic journal operations |
| 02 | 07 | High | Planned | Request idempotency. Unique references reject duplicates without replaying responses |
| 02 | 08 | High | Planned | Authentication. Owner UUIDs identify accounts only |
| 02 | 10 | High | Planned | Authorization. Internal store assumes a trusted caller |
| 02 | 12 | Medium | Planned | Holds. Current availability equals posted balance |
| 02 | 18 | Medium | Planned | FX. Each journal has exactly one currency |
| 02 | 20 | Medium | Planned | Scheduled reconciliation. LEDGER.md provides a manual query |

## Deferred Verification

| Origin | Target | Severity | Status | Evidence and reason to defer |
|---|---|---|---|---|
| 02 | 03 | Medium | Resolved | Repeatable-read contention forced SQLSTATE 40001 and successful retry |
| 03 | 06 | Medium | Planned | 40P01 classification is unit tested and the retry loop has real 40001 coverage. Force a real deadlock with transfer lock paths once available |
| 02 | 15 | Medium | Planned | Two-session SQL and store races cover correctness. Sustained loads need representative business traffic |
| 02 | 22 | Medium | Planned | Production-scale benchmarks need representative history. No throughput guarantee is made |
| 03 | 24 | High | Planned | Network loss at commit is classified conservatively and never replayed. Fault injection needs the chaos harness and request reconciliation |

## Known Technical Debt

| Origin | Target | Severity | Status | Evidence and remediation |
|---|---|---|---|---|
| 03 | 05 | Medium | Open | Complete journals materialize all lines. Bound incoming batch sizes before exposing APIs |
| 02 | 21 | High | Open | Bootstrap role can bypass triggers. Separate application, migration and test privileges before shared use |
| 02 | 22 | Medium | Open | Posting updates account revisions and aggregates history. Profile contention and optimize measured bottlenecks while retaining atomicity |
