# Local wallet transfers

Use synthetic funds and identities on an isolated loopback machine. With
DEV_WALLET_API off, POST /v1/transfers returns 404. Enabling it requires
development or test and literal loopback HTTP and DB hosts. The separate
SANDBOX_FUNDING flag permits deposits. It need not be enabled to spend
existing funds. Only the verified sender can debit. Complete [auth setup](AUTHENTICATION.md) before starting wallet.

## Try it

The disposable path is `make smoke-transfer` with Docker, Python 3 and Go.
The following manual session persists synthetic data. Prepare .env as in
README, then start the server from the project root.

```sh
set -a
. ./.env
set +a
make infra-up
make migrate-up
DEV_WALLET_API=true SANDBOX_FUNDING=true make run-wallet
```

In another shell use curl, uuidgen and jq. Keep both owners and the exact
reference for investigation. The example assumes the default transfer cap.

```sh
BASE=http://127.0.0.1:8081/v1
# Define local_session from AUTHENTICATION.md first.
S=$(local_session)
R=$(local_session)
JSON='Content-Type: application/json'
A_KEY="Idempotency-Key: $(uuidgen)"
B_KEY="Idempotency-Key: $(uuidgen)"
A=$(curl -fsS -H "$S" -H "$JSON" -H "$A_KEY" -d '{"name":"Sender","currency":"INR"}' "$BASE/wallets" | jq -er .id)
B=$(curl -fsS -H "$R" -H "$JSON" -H "$B_KEY" -d '{"name":"Recipient","currency":"INR"}' "$BASE/wallets" | jq -er .id)
FUND=$(uuidgen)
FUND_KEY="Idempotency-Key: $(uuidgen)"
TRANSFER_KEY="Idempotency-Key: $(uuidgen)"
REF=$(uuidgen)
curl -fsS -H "$S" -H "$JSON" -H "$FUND_KEY" -d "$(printf '{"reference":"%s","amount":30000,"currency":"INR"}' "$FUND")" "$BASE/wallets/$A/deposits"
BODY=$(printf '{"source_wallet_id":"%s","destination_wallet_id":"%s","amount":25000,"currency":"INR","reference":"%s"}' "$A" "$B" "$REF")
curl -i -H "$S" -H "$JSON" -H "$TRANSFER_KEY" -d "$BODY" "$BASE/transfers"
curl -fsS -H "$S" "$BASE/wallets/$A/balance"
curl -fsS -H "$R" "$BASE/wallets/$B/balance"
curl -fsS -H "$S" "$BASE/wallets/$A/transactions?reference=$REF"
curl -fsS -H "$R" "$BASE/wallets/$B/transactions?reference=$REF"
```

Expected balances are 5000 and 25000 paise. Stop the service with Ctrl-C.
Run make infra-down to stop local infrastructure while retaining its volume.

## Contract and recovery

POST accepts exactly the five fields in BODY. Both IDs must be canonical
nonzero UUIDs identifying distinct customer liabilities. Only the source
must belong to the selected owner. Both wallets and the request must agree
on INR or USD. Amounts are positive integer JSON tokens in minor units,
bounded by MAX_TRANSFER_MINOR (1 through 100000000, default 100000000).
Use lossless integer parsing for balances. References are case-sensitive,
1–64 ASCII letters, digits, hyphens or underscores, globally unique across
all journals including deposits and reversals.

HTTP 201 returns those fields plus transfer_id (journal UUID) and status
posted. The [OpenAPI contract](../api/wallet.v1.json) includes examples.
See [API.md](API.md) for correlated errors. A conflict does not replay
an earlier response. A deadline during mutation may yield COMMIT_UNKNOWN.
On ambiguous outcomes or disconnects, keep the original reference and
investigate by the owned wallet history query above. Compare type transfer,
direction, currency, amount and journal ID. An empty result while processing
is inconclusive. The line omits counterparty metadata. If destination
confirmation is necessary, reconcile internally before any further action.
Never automatically resubmit or switch references. A reversal is a separate
posted line with reversal_of. The original stays posted.

## Atomicity and contention

internal/wallet validates transport and business inputs. internal/ledger
uses transact with transaction-scoped sqlc queries. Each attempt does the
following inside one PostgreSQL transaction.

1. Resolve and lock both account rows in ascending UUID byte order using
   LockWallet by primary key. FOR NO KEY UPDATE matches the revision write
   and permits foreign-key key-share locks taken by other ledger writers.
2. Check the locked rows for ownership, wallet kind and currency. Check the
   indexed reference before funds so a completed full spend still conflicts
   on repetition. The unique index arbitrates competing inserts.
3. Read the posted balance view in separate statements after both locks.
   At the default READ COMMITTED isolation each statement sees preceding
   committed writers. Higher isolation can abort on a stale revision.
   Reject insufficient funds and destination balances above MaxInt64 minus
   amount before arithmetic. Exact spending to zero is allowed.
4. Reuse the draft, add and post machinery. Debit sender liability, credit
   recipient liability by the same amount. No settlement asset changes.
   The existing trigger updates revisions in UUID order and enforces balance,
   currency, range and nonnegative wallet constraints. Commit releases locks.
   Errors roll back both lines and header. Only confirmed commit returns 201.

Opposite sends, shared sources or destinations and three-way cycles follow
one account order. Deposits and reversals acquire revision locks using the
same trigger order. Unique-index waits (especially competing writers taking
a reference before account locks), other triggers or direct SQL can still
form cycles. Keep external effects out of callbacks. Confirmed 40P01 and
40001 aborts restart the full transaction with the same reference, up to
three retries in the executable. Full jitter starts below 5 ms, doubles
and caps at 250 ms. Cancellation stops waiting. Exhaustion yields 409
CONFLICT. Funds, validation, duplicate and uncertain commit errors do not
trigger retries. No schema changes or independent balance fields are needed.

## Verification design

Run make test-transfer and make test-transfer-concurrency with .env exported.
The latter runs twice with the Go race detector. A start gate releases
independent requests into a five-connection pool under bounded contexts.
A separate SQL check counts every non-fixture journal including partial
drafts and checks each pair, debit and credit sums and balances. A pgx
tracer counts actual serialization and deadlock aborts. The HTTP smoke
test runs two race-enabled processes sharing one disposable database.

TestTransferDeadlock synchronizes two disjoint transfers after draft insert
and before their first entry. A disposable trigger asks for the peer's
source lock. PostgreSQL aborts one victim. A fresh attempt must succeed,
leaving no aborted draft. TestTransferLockCancellation uses pg_blocking_pids
to confirm a real lock wait before cancellation. TestTransferBoundaries
checks minimum, maximum, exact spending, reversal, ownership, overflow
and a trigger failure after both entries. See LIMITATIONS.md for longer
load runs and commit fault injection still outstanding.

## Observed PostgreSQL 17 results

Each row reports one run in minor units. Counts exclude setup journals.
G starts after a 30-unit seed transfer. H starts after a 10000-unit HTTP
transfer. Every row had zero unexpected errors and equal debit and credit
totals. SQL confirmed conservation including E's 50-unit settlement debit.

| Scenario | Initial | Calls | Posted | Rejected | Final | Debits | Credits |
|---|---|---:|---:|---:|---|---:|---:|
| A double spend | 100000/0 | 2 | 1 | 1 | 20000/80000 | 80000 | 80000 |
| B contention | 100000/0 | 100 | 50 | 50 | 0/100000 | 100000 | 100000 |
| C opposite | 100/100 | 2 | 2 | 0 | 110/90 | 30 | 30 |
| D same reference | 100/0 | 8 | 1 | 7 | 0/100 | 100 | 100 |
| E deposit and send | 100/0 | 2 | 2 | 0 | 120/30 | 80 | 80 |
| F cycle | 100/100/100 | 3 | 3 | 0 | 120/90/90 | 60 | 60 |
| G reversal and send | 70/130 | 2 | 2 | 0 | 80/120 | 50 | 50 |
| H two processes | 100000/10000 | 2 | 1 | 1 | 20000/90000 | 80000 | 80000 |

A–G recorded zero retryable aborts across repeated race runs. H does not
expose retry counts. D rejected duplicates, all other rejections were
insufficient funds. Additional two-request fan-out and fan-in tests posted
both movements. A competing reversal and full spend admitted exactly one.
Each forced cycle observed one 40P01, three draft attempts, two committed
journals, balances 5/5/5/5 and 10 per side. Cancellation left balances
10/0 and no operation journal. These are bounded correctness results.

TestTransferConcurrentSerialization holds a revision update until a
repeatable-read transfer blocks. Committing the update forced one 40001
on the lock. The fresh attempt posted the same reference once, moving
5 units from 10/0 to 5/5. Repeated race-enabled runs passed.

## Durable keys
Reuse TRANSFER_KEY and BODY together for outcome resolution. A new key
colliding with an existing financial reference remains a conflict. See
[IDEMPOTENCY.md](IDEMPOTENCY.md).

## Cross-transport recovery

WalletService.Transfer passes normalized UUIDs and exact amounts to the same transaction-bound service. RPC and REST share deterministic locks, ownership checks and the original journal ID. A deadline does not establish rollback. Follow [safe recovery](GRPC.md) using the same key, destination, amount, currency and business reference.
