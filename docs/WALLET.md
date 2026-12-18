# Development wallet API v1

This is a synthetic local accounting sandbox. Deposits simulate funding. No
provider is contacted. Never use real identities, real money or shared environments.

## Quick start

For an isolated automated run use `make smoke-wallet`. It builds both commands,
uses Python 3's standard library, creates a temporary PostgreSQL 17 container,
checks HTTP behavior and SQL, restarts its own database and removes the
container and anonymous volume. It ignores application environment settings.

The following manual run intentionally persists synthetic wallets and journals
in your local development database. First start auth and define local_session from [auth setup](AUTHENTICATION.md).

```sh
set -a
. ./.env
set +a
make infra-up
make migrate-up
make migrate-status
go build -o bin/wallet ./cmd/wallet
DEV_WALLET_API=true SANDBOX_FUNDING=true ./bin/wallet
```

In another shell with curl, uuidgen and jq, use a fresh synthetic owner.
Keep the session, ID and REF for later investigation.

```sh
BASE=http://127.0.0.1:8081/v1/wallets
H=$(local_session)
REF=$(uuidgen)
JSON='Content-Type: application/json'
CREATE_KEY="Idempotency-Key: $(uuidgen)"
DEPOSIT_KEY="Idempotency-Key: $(uuidgen)"
ID=$(curl -fsS -H "$H" -H "$JSON" -H "$CREATE_KEY" -d '{"name":"Savings","currency":"INR"}' "$BASE" | jq -er .id)
curl -fsS -H "$H" "$BASE"
curl -fsS -H "$H" "$BASE/$ID"
curl -fsS -H "$H" "$BASE/$ID/balance"
BODY=$(printf '{"amount":10000,"currency":"INR","reference":"%s"}' "$REF")
curl -i -H "$H" -H "$JSON" -H "$DEPOSIT_KEY" -d "$BODY" "$BASE/$ID/deposits"
curl -fsS -H "$H" "$BASE/$ID/balance"
curl -fsS -H "$H" "$BASE/$ID/transactions?limit=20"
curl -fsS -H "$H" "$BASE/$ID/transactions?reference=$REF"
```

After a confirmed 201, submitting the same deposit with a new key gives 409 and leaves
the balance unchanged. Never automate a second attempt after a timeout or
ambiguous response. Stop with Ctrl-C, then `make infra-down` in the configured
shell. The development volume persists.

## Identity and scope

The executable installs business routes only when DEV_WALLET_API=true.
Both toggles default to false and accept only true or false. Funding requires
SANDBOX_FUNDING=true and the API toggle. The environment must be development or
test and both HTTP_HOST and DB_HOST must be literal loopback addresses.
Staging, production, hostnames and wildcard binds fail configuration validation
when the API is enabled. With the API off the routes return 404. With only
funding off deposit requests return 403.

Every business request requires one Bearer access token. The verified subject
determines the owner. Do not forward, tunnel, publish or proxy this listener. The service checks immutable owner and account kind before each
wallet operation. Foreign wallets and system accounts return the same 404 as
missing wallets. History also scopes the SQL query and cursor to the owner.

## Boundaries and accounting

cmd/wallet validates configuration and composes httpx with internal/wallet.
The latter owns routing, input validation, service policy, response DTOs and
ledger error translation. The concrete ledger store owns SQL and transaction
management. No generated database struct is serialized.

A new wallet is a credit-normal liability account with a database-generated
UUID and timestamp. Owner plus currency is unique. No opening journal exists.
The list is ordered by currency then UUID and contains at most two items.
Balances always come from account_balances. Draft and void lines do not count.

With funding enabled, startup reserves one debit-normal asset for INR and one
for USD. The UUIDv5 URL namespace input is
`https://github.com/sahilleth/Payzappgo/sandbox/settlement/{currency}`.
Initialization inserts in a stable order in one transaction with ON CONFLICT
(id) DO NOTHING, then checks the reserved ID, null owner, name
sandbox-settlement, currency, kind and normal side. Existing records are
never reset or deleted. A collision fails closed. Failed startup initialization
can be retried on the first valid funding call. Readiness measures connectivity,
not successful seeding. Initialization creates no entries. No migration is needed.

Each deposit requires a globally unique, case-sensitive reference. Supply
a random UUID to minimize collisions. The service selects the settlement ID,
debits that asset and credits the selected liability for the same amount and
currency. ledger.Execute creates a draft, adds the two lines, posts, reads
back and commits. A 201 follows confirmed commit. The database applies all
existing balance, immutability, overflow and reversal checks. The ledger retries
only confirmed deadlock or serialization aborts. No client-selected funding
account, transaction type or journal array is accepted.

Amounts are base-10 integer JSON tokens, 1 to 100000000 per deposit. INR
100.00 is 10000 paise and USD 25.50 is 2550 cents. Quoted numbers, decimals,
exponents and int64 overflow are rejected. Responses preserve exact int64 JSON
tokens. JavaScript clients must parse large responses with a lossless JSON
parser into BigInt or decimal integers before converting or formatting.
Ordinary JSON.parse into Number can lose precision above 9007199254740991.

## History and outcome investigation

History is a page of posted wallet **lines**. Each line includes its transaction
ID, reference, type, direction, amount, currency, posting time and state. A
reversal is a separate opposite line with reversal_of pointing to the original.
Internal journals can have multiple wallet lines with the same transaction ID.
Other accounts, descriptions and counterparties are omitted.

Use limit 1–100, default 20. The query sorts by posted_at descending then
entry ID descending, fetches one extra row and emits next_cursor only when
more rows exist. Send it unchanged as cursor. The token is unpadded URL-safe
base64 of an eight-byte positive entry ID. It is opaque to clients, unsigned
and confers no authority. PostgreSQL resolves the timestamp only from a posted
anchor belonging to the selected wallet and owner. The next page uses a strict
tuple comparison. Newer postings ahead of the cursor appear on refresh.
Later commits behind it can appear during traversal. This is not a frozen snapshot.

After COMMIT_UNKNOWN, a timeout or disconnect, query transactions with
reference alone and compare wallet, reference, amount, currency and state.
An empty array is inconclusive while the write may still be completing.
Recheck or investigate the journal before taking further action. Never switch
references to bypass a conflict. Unique references reject duplicates without
fingerprinting or replaying prior responses. Matching keys replay committed results. If wallet creation is uncertain, list the selected owner's wallets.

The Go ledger accepts at most 100 entries per complete journal. Execute checks
before creating a draft. AddEntry checks under a journal lock, Reverse checks
the source count and complete reads fetch at most 101 rows, rejecting oversized
journals without returning truncated data. Direct SQL remains subject to the
existing accounting triggers, without a new database-wide line limit.

## Verification

See [API contracts](API.md), [OpenAPI](../api/wallet.v1.json),
[parity](REFERENCE_PARITY.md) and [limitations](LIMITATIONS.md).
Run make test-wallet with the exported local configuration for race-enabled
isolated integration and handler tests. Use make smoke-wallet for the compiled
executable. The disposable tests cover eight-way contention, an injected
posting failure, exact maximum funding, reversal visibility and 99 lines with
one posting timestamp. The smoke run independently checked two debit/credit
pairs of 10000 and 250 paise and a final balance of 10250.

## Transfers
DEV_WALLET_API also enables POST /v1/transfers independently of deposits.
See [TRANSFERS.md](TRANSFERS.md) for limits, identities and examples.
Both wallets see type transfer with a shared transaction_id and posting time.
Use the existing reference filter on the owned wallet to investigate an outcome.

## Mutation identity
Use the same saved key and body to replay a successful creation or deposit.
A changed wallet path under the same deposit key conflicts. See
[IDEMPOTENCY.md](IDEMPOTENCY.md).

## WalletService

Use [generated RPC methods](GRPC.md) with the same verified owner, funding toggle and deposit ceiling. The posted balance is distinct from the movements in ListTransactions. A reference filter excludes cursor and page size. Each response exposes only entries for the requested owned wallet.
