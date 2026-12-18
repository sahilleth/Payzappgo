# Foundation decisions

- Go 1.26.11 matches reference main and exceeds Episode 01's 1.26.5.
  Local toolchain 1.27.5. pgx v5.13.0 matches main and supplies pooling.
- Use standard HTTP routing and slog to keep dependencies small. Development uses
  text. Test, staging and production use JSON with service and environment fields.
- Keep database connectivity out of liveness. Bound readiness using a request-derived
  context. Require the write timeout to exceed the ping budget.
- Pin the PostgreSQL 17 Alpine image digest verified on ARM64. Host port 15432 avoids
  an existing listener on 5432. Leave Redis and NATS for their authorized chunks.
- Generate a per-installation password and require it at startup. Loopback defaults
  keep local services private to the host.

## Ledger

- Pin golang-migrate v4.20.1 to match reference main. A small Go command passes
  pgx configuration in memory, avoiding a global CLI and passwords in arguments.
  Keep the current database and volume. Separate databases for future services
  can be provisioned when needed.
- Model wallets as owner-linked liabilities. A posted-only view avoids cache
  drift. Exact integral numeric values bounded to the positive bigint range
  reject fractions before coercion. Single-currency journals exclude FX.
- Validate at the explicit posting transition so unfinished drafts can persist.
  Seal entries and verify linked reversals. Write revisions to serialize competing
  operations, accepting extra writes and balance scans to enforce spending limits.

## Persistence

- Use Episode 03's sqlc 1.31.1 and google/uuid 1.6.0. A digest-pinned
  container generates pgx/v5 bindings directly from the real migrations.
- Keep pgtype.Numeric behind exact int64 conversion. Explicit mapping removes
  revision counters and database null wrappers from caller-facing records.
- Migration 2 adds machine-readable trigger diagnostics because 23514 alone
  cannot identify insufficient funds, invalid reversals, imbalance or overflow.
  The original migration stays unchanged. The down script restores its function.
- Retry only complete transactions aborted by serialization or deadlock.
  Preserve lazy startup for independent health and readiness probes.

## HTTP platform

- Retain the existing configuration keys and lazy pool. Enforce database,
  execution and write budgets in increasing order to leave time for a response.
- Keep handlers synchronous. Suppress late writes and abort committed failures
  to avoid concurrent writers and misleading success bodies.
- Preflight even unknown-length bodies within a fixed budget so routes that
  ignore payloads still return 413 on oversized requests.
- Use static routes, field allowlisting and a fixed public error catalog.
  Preserve the existing probe bodies and distinguish uncertain commits from
  confirmed conflicts. Only the wallet adapter depends on ledger codes.

## Wallet sandbox
- Keep the two local switches independent so metadata testing needs no settlement
  accounts. Require explicit identity for every operation to exercise ownership.
- Deterministic asset IDs and conflict verification reuse migration 2 without
  reseeding. Post both lines through Execute to preserve rollback and retry rules.
- Resolve an entry cursor against scoped posted rows to avoid trusting client
  timestamps. Entry IDs break ties when one journal has multiple lines.
- Treat write deadlines conservatively because a late commit can survive client
  cancellation. Investigate by reference instead of replaying the write.

## Transfer decisions
Reuse the wallet listener and owner-filtered history by reference to avoid a
second journal read API. Keep the transfer limit configurable below the sandbox
ceiling. Use UUID-ordered FOR NO KEY UPDATE to serialize revision writers while
permitting entry foreign-key checks. Reuse migration 2 and transaction retries.
The posted description wallet-transfer identifies these lines for display.
It confers no access rights.

## Durable replay
Use transaction-scoped advisory locks and a completed-only table. This
avoids abandoned claims and lease takeover races. Verify every cache hit
against the retained row to prevent stale responses. Indefinite retention
costs storage but keeps retries safe beyond Redis eviction. Only successful
operations consume a key. Rejections can be retried after conditions change.

## Chunk 08

A single lock per user serializes session changes including logout-all. This trades per-user parallelism for a predictable revocation boundary. Reuse commits a durable revocation. Lost refresh responses require sign-in because persisting a recoverable bearer would expand exposure. Offline Ed25519 validation keeps wallet reads independent of auth availability, with residual access until expiry plus skew. Separate databases remove credential access from wallet queries. Local bootstrap privileges still require separation.

## Chunk 09

Use separate loopback listeners in the existing processes. Sharing service instances keeps one concurrency budget per auth process. The client uses explicit opt-in credentials and deadlines. Preserve the existing JSON receipts, encoding version and PostgreSQL locks to support cross-transport replay without migration. Reference investigation uses the existing owner-scoped history query. Keep reflection disabled and distribute versioned descriptors instead. Reject TLS configuration until a verified trust and certificate lifecycle is available.

## 10 — Gateway admission and backend protection

Use generated clients for both services to avoid forwarding arbitrary HTTP credentials or exposing new backend paths implicitly. Keep JWT verification at both boundaries. Financial replay belongs to wallet PostgreSQL. Use Redis fixed windows for bounded admission, with independent gateway and auth quotas. The auth service enforces account protection across both transports. Prefer a temporary 503 over silently admitting work without shared protection. Retain the registration conflict until a uniform verified enrollment flow can replace the profile response. See [rate limits](RATE_LIMITING.md).
