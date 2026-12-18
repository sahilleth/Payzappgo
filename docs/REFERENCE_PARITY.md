# Reference parity

Episodes 01–10 inspected at e72c8be, 28eeb85, 3a0159f, 32b45e6, b0b2c7f, 99d60ba, 6f4e9c4, b0bfb00, 4fe2802 and 907908a. Later rows use branch history for inventory only.
Statuses are Implemented, Partial, Pending, Not verified and Not applicable.
Pending indicates work outside the current implementation. Partial means only
some features exist. No later episode has undergone full source or runtime review.

| Reference | Feature | Status |
|---|---|---|
| ep01 | Go module, wallet port 8081, GET /healthz, signal drain | Implemented |
| ep01 | PostgreSQL 17, named volume, port, health check | Implemented |
| ep01 | Compose Redis | Implemented |
| ep01 | Compose JetStream | Pending |
| ep01 | Original module path and fixed container name | Not applicable |
| Local additions | Readiness, validated settings, pgx pool, tests | Implemented |
| ep02 | Account ownership, UUID journals, directed entries, currency keys | Implemented |
| ep02 | Journal balancing, append-only history and derived balances | Implemented |
| ep02 | Versioned up, one-step down and version reporting | Implemented |
| ep02 | CLI scaffold (local migrate-create) | Implemented |
| ep02 | Separate wallet and auth databases via explicit provisioning. Transfer database pending | Partial |
| ep02 | Multi-currency journals balanced per currency | Partial |
| Local additions | Sealed posting, exact reversals, overdraft guards and isolated SQL suite | Implemented |
| ep03 | SQL generation and ledger persistence | Implemented |
| ep04 | Shared configuration, logging, middleware and errors | Implemented |
| ep05 | Wallet creation, metadata and posted balance | Implemented |
| ep05 | Atomic sandbox deposits | Implemented |
| ep05 | Settlement currency coverage | Partial |
| ep05 | Posted entry history and keyset pagination | Implemented |
| ep05 | Handler validation and integration tests | Implemented |
| ep06 | Wallet transfer route and validation | Implemented |
| ep06 | Ordered account locks and atomic posting | Implemented |
| ep06 | Funds errors and bounded retries | Implemented |
| ep06 | Concurrent spending and conservation tests | Implemented |
| ep07 | Idempotency and Redis | Implemented |
| ep08 | Authentication and token rotation | Implemented |
| ep09 | Wallet gRPC and contracts | Implemented |
| ep10 | Gateway, ownership and rate limits | Implemented |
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

## Episode 03 comparison

The 28eeb85 to 3a0159f diff adds sqlc configuration, generated pgx/v5 DBTX
and WithTx bindings, pool startup, account creation, owner listing, lookup,
derived balances, newest-first keyset entries and atomic journal posting.
Its store aliases generated records, wraps driver errors and translates a
missing account. Tests gated by WALLET_TEST_DATABASE_URL cover funding,
imbalance rollback and missing accounts.

PayzappGo covers those store operations with separate wallet and system methods.
It retains lazy connectivity and independent probes instead of the reference's
startup ping. It also generates a Querier interface, converts exact numeric
values, seals drafts explicitly, verifies inverse entries, maps typed errors
and retries confirmed transaction conflicts. Tests require real disposable
databases. Reference startup pool tuning is not adopted.

## Episode 04 comparison

The 3a0159f to 32b45e6 diff adds aggregated environment parsing, wallet-specific
settings, text and JSON slog with context attributes, request ID validation,
access recording, panic recovery, strict JSON helpers and application errors.
The reference tests cover grouped configuration failures, IDs, chain order,
access logs, recovery, decoding and error envelopes. The reference wires
middleware and signal-driven draining in the wallet and configures pgx pool size.

PayzappGo extends existing typed configuration and split database settings,
injects the logger without global replacement and shares server lifecycle.
Validated incoming IDs follow the same character set and length. UUIDs replace
invalid IDs. Route templates replace raw paths in logs. No panic value or stack
is logged. Recovery aborts committed failures. An HTTP catalog and wallet
adapter keep ledger codes independent. Additional coverage includes cancellation,
bounded payloads, secure headers, concurrent request isolation, real dependency
recovery and in-flight shutdown. Version stamping and reference-specific
environment variable names are outside the local contract.

## Episode 05 comparison

Read-only comparison of origin/ep04 (32b45e6) to origin/ep05 covered 12 files.
The supplied 9cbace3 could not be resolved. Both the local branch reference and
upstream advertised b0b2c7f9b5e41fc4c69933c7e3b009222341c6c3. The assessment
applies to that branch tip.

The reference adds wallet handlers, a service, query integer validation and
integration cases for creation, deposits, pagination and invalid queries.
It accepts owner_id in the body and defaults names. Here a required name and
explicit development header scope creation, listing and all individual reads.
A mismatched owner or system ID is hidden. Both implementations cap deposits
at 100000000 minor units and debit settlement while crediting the wallet.

Reference migration 000002_wallets distinguishes wallet and system ownership,
adds partial uniqueness for owner/currency and system name/currency, indexes
account and entry ID and seeds EUR, GBP, JPY and USD settlement accounts.
Rollback retains the systems. Existing owner constraints and indexes here
support the business operations. Deterministic INR and USD assets initialize
without migration changes. Additional reference currencies remain unsupported.

The reference /entries uses descending ID and a base64 before token. Here
/transactions uses posted time and ID with owner-scoped anchor validation.
Both fetch a lookahead row and default to 20 with a maximum of 100. The local
contract also supports reference investigation and explicit reversal links.
Concurrency, rollback and executable HTTP tests extend the reference coverage.

## Episode 06
Local origin/ep06 and upstream refs/heads/ep06 both resolved to
99d60ba450aac43adee32e1a67c8b8cbf902c1b7, matching the recorded short ID.
The diff from b0b2c7f changed 14 files and added no migration. The reference
POST /v1/transfers accepts from, to, amount and currency and returns transaction
metadata. Its wallet store takes UUID-sorted FOR UPDATE locks, reads the
source balance and posts two lines in one transaction. It uses the database
default isolation, 422 for insufficient funds and five total attempts on
40001/40P01. Tests include ten competing withdrawals from one wallet via
transfers and 200 randomized sends across four wallets.

PayzappGo uses explicit source and destination fields, owner checks, a required
global reference, a posted receipt and scoped investigation. Its narrower
row locks match revision updates. The executable keeps three retries after
the first attempt. Deterministic contention cases, real deadlock injection,
recipient range checks and two-process tests are detailed in TRANSFERS.md.

## Episode 07
Local origin/ep07 and the upstream branch match
6f4e9c4ab08f81b0456c5be5f39379545246c50e. Compared with 99d60ba, 19
files change. The reference adds migration 3, go-redis v9.23.0, a lazy
client with short timeouts, handler-level typed JSON fingerprints, a retry
storm test and PostgreSQL result storage for deposits and transfers.
Its caller is anonymous. It uses method, path and decoded body, raw keys up
to 255 bytes, a one-minute claim lease, 24-hour database cleanup and one-hour
Redis caching. Mismatch returns 422, active claims return 409 and replay
uses Idempotent-Replayed.

The reference commits financial work and completion together. Its separate
claim can survive a crash, lease takeover lacks an attempt token, cleanup
can erase replay evidence and cache hits trust Redis without checking the
durable row. PayzappGo includes wallet creation, scopes by owner and operation,
hashes keys, uses 409 for mismatch, waits on a transaction lock and retains
completed responses indefinitely. Redis is optional and every hit requires
PostgreSQL verification. The local header is Idempotency-Replayed. See
[verification and retention](IDEMPOTENCY.md).

## Episode 08

Local origin/ep08 and remote ep08 both resolved to b0bfb000c09a00634e8c6677d5a1b1fbb2818fa7. The ep07 comparison touched 28 files (+1478/−12). The standalone reference adds registration, login with dummy verification, EdDSA issuance, JWT profile, opaque-token logout and refresh. Its two migrations store users and hashed refresh tokens with family, parent, rotation and revocation fields. Refresh locks the token and commits family revocation on reuse. Tests cover passwords, access tokens, login, rotation and reuse. The diff leaves wallet routes unprotected.

PayzappGo implements those capabilities with deliberate contract differences. Logout uses a verified session, logout-all is additional, and a separate family row fixes absolute expiry. User-first locks coordinate multiple processes. Auth migration 1 adds token lineage and events. We use two Argon2 lanes instead of four, a 256-byte ceiling instead of 128 runes, pinned audience and key ID, and JWT checks before wallet replay. The reference pins jwt v5.3.1 and x/crypto v0.59.0. Our tested versions are v5.4.0 and v0.62.0. Both designs require protection against stolen bearer credentials.

## Episode 09

Read-only local and remote origin/ep09 both resolved to 4fe2802e759c11276159f329d7c0250b9525a863. The ep08 comparison covers 18 files (+1711/−17). The reference has proto/wallet/v1, generated gen/wallet/v1, Buf v2 STANDARD lint and FILE breaking policy. Unary GetWallet, GetBalance and Transfer use int64 minor units and timestamps. Generated Go stubs use grpc-go v1.85.0, Protobuf v1.36.12 and protoc-gen-go-grpc v1.6.2.

The reference runs HTTP and gRPC in cmd/wallet, optionally exposes reflection and shuts down health before draining both listeners. Interceptors handle request IDs, logs, recovery, status details and Bearer metadata. It allows public services by name. The client uses plaintext, round robin, caller-aware deadlines and up to three attempts on selected statuses. Its transfer key is a request field and its fingerprint includes the RPC method and deterministic Protobuf bytes. Tests use bufconn for authentication, health, status and replay.

| Capability | Status | PayzappGo choice |
|---|---|---|
| Three reference wallet calls | Implemented | Namespaced v1 with metadata keys and shared REST input |
| Auth and other wallet operations | Implemented | Six auth and seven wallet methods including filtered history |
| Unary authentication and errors | Implemented | Exact public method allowlist and ErrorInfo reasons, sanitized logs |
| Readiness and shutdown | Implemented | Periodic database probes and a bounded Watch drain |
| Client and propagation | Implemented | Trusted literal loopback, explicit credentials and bounded calls |
| Reflection, round robin and automatic transfer policy retries | Not applicable | No discovery plane, local descriptors and caller-managed recovery |
| Mixed retry and contention tests | Implemented | Disposable PostgreSQL and Redis, network clients and two wallet processes |

The packages and payloads intentionally differ from the reference wire API. REST and RPC retries in PayzappGo must find the same previously committed result. Signing keys, session rotation and ledger posting remain in existing services.

## Episode 10

Read-only comparison of origin/ep09 (4fe2802) against origin/ep10 verified 907908ad7b9e70b4d7d4b0824a112e46b3f51e78, matching the requested revision. The reference adds a gateway executable, configuration, wallet RPC changes, request examples, proxy, CORS, error and atomic limiter tests.

| Area | Reference behavior | PayzappGo decision |
|---|---|---|
| Routing | Auth HTTP proxy including protected prefix, five wallet RPC routes | Explicit six auth and seven wallet mappings with list, history and reference search |
| Credentials | Public register/login/refresh, protected JWT routes and user/IP limits | Verify Ed25519 twice, allowlist metadata and retain wallet subject ownership |
| Admission | Redis TIME token bucket, default 20/IP and 120/user per minute, fail open on Redis errors | Atomic expiring fixed windows with global, network, account and subject limits. Fail closed to preserve abuse controls |
| HTTP | Default :8080, localhost browser origin, 64 KiB, 5s auth and 3s wallet deadlines, health and bounded shutdown | Loopback only, empty origin list, 8 KiB, shared configurable RPC budget, dependency readiness and forced close |
| Errors | Translate RPC status/details and propagate message | Allowlisted reasons and locally defined public messages only |
| Assurance | Proxy, mapping, bucket and atomicity tests | Added real dual-process limits, mixed transports, outages, cancellation, accounting and restart checks |

Functional scope implemented with intentional differences in algorithm, error messages, exposed headers and transports. No raw reference code copied. See [network evidence](GATEWAY.md#chunk-10-network-evidence).
