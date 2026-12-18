# Durable mutation replay

## Contract

All three development mutations require one Idempotency-Key header, including
wallet creation. GET and the probes are unchanged. Use a new random UUID per
logical operation and persist it with the intended request before sending.
The parsed value is case sensitive and must match `^[A-Za-z0-9_-]{1,128}$`.
Missing, empty, repeated or invalid values give 400 INVALID_REQUEST. The HTTP
parser can reject invalid control bytes before dispatch. No raw key is logged
or persisted. A key provides no identity or authorization.

| POST operation | Scope name | Fingerprinted request |
|---|---|---|
| /v1/wallets | create | name, currency |
| /v1/wallets/{id}/deposits | deposit | wallet UUID, amount, currency, reference |
| /v1/transfers | transfer | source and destination UUIDs, amount, currency, reference |

Verify the JWT before accessing either cache or durable receipts. Scope by subject,
excluding session and token values so replay survives credential rotation.
The funding toggle and route checks still precede replay. The result lookup
uses the validated owner UUID. Wallet ownership is immutable in this schema.

A first success returns 201. A matching retry returns the original status,
JSON payload, resource or journal UUID and business reference with
`Idempotency-Replayed: true`. Wallet Location is reconstructed from the stored
ID. Security headers and correlation IDs are generated per attempt. Supply
a fresh X-Request-ID or omit it. No caller headers, cookies or raw request
bodies enter the response store. A reversal does not change a historical
receipt. Query posted history for subsequent activity.

## Local exercise

Prepare .env using README and complete [auth setup](AUTHENTICATION.md). Choose a
free loopback port before starting Redis. Override REDIS_PORT in both shells
if 16379 is occupied. Never stop or flush an unrelated server.

```sh
set -a
. ./.env
set +a
make infra-up
make migrate-up
make migrate-status
DEV_WALLET_API=true SANDBOX_FUNDING=true REDIS_ENABLED=true make run-wallet
```

Use the second shell in [TRANSFERS.md](TRANSFERS.md) to create and fund the
wallets. Keep S, BASE, JSON, BODY and TRANSFER_KEY from that session. After
the first transfer, submit the same logical operation and then a mismatch.

```sh
curl -i -H "$S" -H "$JSON" -H "$TRANSFER_KEY" -d "$BODY" "$BASE/transfers"
CHANGED=$(printf '%s' "$BODY" | jq '.amount=24000')
curl -i -H "$S" -H "$JSON" -H "$TRANSFER_KEY" -d "$CHANGED" "$BASE/transfers"
```

Expect the original 201 and then 409 IDEMPOTENCY_KEY_REUSED. Stop the service
with Ctrl-C and run make infra-down. The PostgreSQL volume persists. For an
automated disposable outage, restart and TTL exercise use make smoke-idempotency.
Use make test-redis for the disposable cache client tests. With the local
database settings exported, run make test-idempotency and
make test-idempotency-concurrency for the race-enabled database suites.

## Canonical identity

The scoped primary key consists of the owner UUID, operation and SHA-256
digest of the client's key. The cache namespace uses the full SHA-256 of
Go JSON encoding of [1, owner, operation, digest-byte-array]. Its first
eight bytes interpreted as signed big-endian int64 select a transaction
advisory lock. A lock hash collision can cause extra waiting. All lookups
still compare the full database key.

Fingerprint v1 hashes the compact Go JSON encoding of an array containing
version 1, owner UUID, operation, resource UUID (nil UUID outside deposits)
and the decoded typed request with fixed JSON tags and struct field order.
UUIDs are canonicalized. Names and references retain exact case. Amounts
are integer tokens decoded into int64. Unknown fields, duplicate field
names and trailing JSON are rejected. Whitespace, input key order, cache
settings, timestamps and correlation IDs do not participate. Keep v1
encoding stable across releases. A future version needs a reader for retained
rows and must preserve the coordination scope.

## PostgreSQL transaction

Migration 000003 adds mutation_results. Row existence means completed.
The composite primary key enforces scoped uniqueness. Checks bound the two
digests to 32 bytes each, status to 201, version to 1 and response JSON bytes
to 2–4096. Financial results require a transactions foreign key. Creation
results have none. Created and completed timestamps support accounting for
storage growth. No pending state is committed.

1. Read an optional cache candidate before entering the retry loop.
2. Begin READ COMMITTED and acquire pg_advisory_xact_lock before account
   or journal locks. A separate query after acquisition sees the preceding
   commit. No polling, lease takeover or persistent orphan is needed.
3. Check the full key, version and fingerprint. Return a matching result or
   reject a mismatch. For a miss, bind the service to the current sqlc queries.
   Nested store operations join the transaction without an independent pool.
4. Wallet creation inserts its account. Transfers take the existing ordered
   account locks. Deposits and transfers use the existing double-entry journal
   and sorted revision updates. Serialize the successful DTO, enforce its
   size and insert the receipt before committing. Errors abort the entire unit.
5. After confirmed commit only, populate the cache as needed and write the
   HTTP response. Never make Redis calls in a financial retry callback.

The wait is bounded by the request deadline and an internal ten-second cap.
Cancellation releases the transaction lock on rollback. Deadlock and
serialization aborts restart the whole transaction including key acquisition
under the existing bounded jitter policy. See [TRANSFERS.md](TRANSFERS.md).

## Failures and recovery

| Condition | Outcome |
|---|---|
| Invalid JSON or key, identity failure, disabled route | Standard 400, 403 or 404, no record |
| Different valid payload under a completed key | 409 IDEMPOTENCY_KEY_REUSED without original details |
| Duplicate global business reference under a fresh key | 409 CONFLICT independently of the key |
| Insufficient funds or invalid business input | 422, no stored failure. A later attempt can succeed after funding |
| Confirmed rollback, cancellation, storage failure or exhausted retries | No successful result retained for the failed execution |
| Deadline during mutation or uncertain commit | COMMIT_UNKNOWN when a response can still be written. The client may instead observe a disconnect |
| Redis unavailable or corrupt | PostgreSQL decides. Readiness continues to depend on PostgreSQL |

Never automatically replay a commit error. To resolve an ambiguous outcome,
investigate owned history by reference, and submit only the same owner, key,
path and payload when retrying the operation is intended. A retry waits for
the original transaction to finish. A committed receipt replays. Absence
after acquiring the same transaction lock allows fresh execution because
the earlier holder cannot commit later. A retry may therefore move funds
if the earlier attempt rolled back. A lost HTTP response is distinct from
database connection loss during commit. The latter remains a Chunk 24 test.

## Optional cache and retention

Compose pins Redis 8.12.2 by image digest on loopback. Its memory limit is
192 MiB with a 64 MiB allkeys-lru cache and persistence disabled. The Go client
defaults off. Dial, read and write deadlines default to 100 ms each, with
one dial attempt, no command retries and up to eight pooled connections.
Startup ping failure produces a fixed warning. The client closes at shutdown.
Use the optional private REDIS_PASSWORD on a trusted isolated host. The default
empty password assumes no other untrusted local clients. Redis DB defaults to 0.

The cache key is payzappgo:idem:v1: followed by the scope hash in hex.
GETRANGE reads at most 32 fingerprint bytes, 4096 response bytes and one
overflow byte. PostgreSQL compares SHA-256 of the candidate body with the
stored payload hash during lookup. It omits payload transmission on a match.
The database still verifies the fingerprint and returns the status. Missing,
corrupt or expired entries cannot authorize work. Cache hits still cost a
database transaction and no latency improvement is assumed.

IDEMPOTENCY_CACHE_TTL ranges from 1s to 24h and defaults to 15m. Durable
results have indefinite retention. There is no cleanup job or reuse horizon.
Expect one bounded row plus index overhead per success. Future archiving
must preserve collision and replay evidence before deleting any row.
The down migration refuses a nonempty table. Never roll it back against
development or shared financial data. A rejected down can leave a dirty
migration flag requiring operator review.

## Observed verification, 2026-12-17

Counts below cover only the named operation and its attempts. Setup and
additional negative assertions are excluded. A–C and H used disposable
PostgreSQL through Go HTTP handlers. D–G, I and J ran in sequence twice
through race-built executables sharing disposable PostgreSQL and Redis.
Totals are minor units per side. Each case conserved funds, had zero
unexpected failures and returned no in-progress responses.

| Case | Initial | Calls | Originals | Replays | Conflicts | Final | New results | Journals | Debit | Credit |
|---|---|---:|---:|---:|---:|---|---:|---:|---:|---:|
| A identical | 100/100/0 | 100 | 1 | 99 | 0 | 90/100/10 | 1 | 1 | 10 | 10 |
| B different amounts | 100/100/0 | 2 | 1 | 0 | 1 | 90/100/10 | 1 | 1 | 10 | 10 |
| C independent owners | 100/100/0 | 2 | 2 | 0 | 0 | 90/90/20 | 2 | 2 | 20 | 20 |
| D two processes | 1000/0 | 2 | 1 | 1 | 0 | 990/10 | 1 | 1 | 10 | 10 |
| E Redis offline | 990/10 | 2 | 1 | 1 | 0 | 980/20 | 1 | 1 | 10 | 10 |
| F eviction after restart | 980/20 | 2 | 1 | 1 | 0 | 970/30 | 1 | 1 | 10 | 10 |
| G wallet restart | 970/30 | 2 | 1 | 1 | 0 | 960/40 | 1 | 1 | 10 | 10 |
| H forced save failure | 100/0 | 3 | 1 | 1 | 0 | 90/10 | 1 | 1 | 10 | 10 |
| I discarded response | 960/40 | 2 | 1 | 1 | 0 | 950/50 | 1 | 1 | 10 | 10 |
| J one-second TTL | 950/50 | 2 | 1 | 1 | 0 | 940/60 | 1 | 1 | 10 | 10 |

B allows either 10 or 11 to win. This run recorded 10. H includes one
expected HTTP 500 with no journal or result, a new success and a replay.
The injected 40001 on receipt insertion also recovered after two attempts
with a single result. Cancellation of a blocked key and oversized response
serialization both left 100/0 with zero journals. A forged cache candidate
was replaced only after an independent connection could see the committed
receipt. Real Redis tests covered bounded reads, corruption, owner isolation,
16 concurrent callers, ping and client shutdown.

The HTTP run first created two wallets and posted a 1000-unit deposit.
Independent SQL verified the deposit and six transfer pairs, nine results,
seven journals and fourteen entries. The retry after discarding the HTTP
response body recovered the journal ID verified in wallet history. Readiness
stayed 200 during cache outage. Cache repopulation was observed after eviction
and after measured expiry. These tests make no production load guarantee.

## RPC compatibility

The RPC metadata key idempotency-key follows the HTTP validation rules. Scope, canonical Go input, v1 hash, resource UUID and operation remain unchanged. Store.Once returns the JSON response saved inside the original transaction. RPC decodes that receipt into its domain type and returns a typed message with idempotency-replayed on replay. Both directions were exercised with Redis available and durable recovery was checked during outage. The original migration 3 remains unchanged. See [mixed scenarios](GRPC.md).

## Gateway replay

Gateway requests use unchanged wallet RPC operation names, inputs and receipts. Every attempt consumes admission budget, including replays. A limiter outage blocks gateway admission while direct wallet operations can still use PostgreSQL without the optional cache. [TestGateway](GATEWAY.md#chunk-10-network-evidence) checked a single ID over all three paths, token rotation and restart.
