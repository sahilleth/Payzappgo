# Architecture

## Running today
The host wallet process binds 127.0.0.1:8081. Its HTTP handler answers
liveness directly. Readiness acquires a pgxpool connection and pings PostgreSQL
through 127.0.0.1:15432 routed to container port 5432. A named volume stores data.
The pool connects on demand, allowing startup and recovery during database outages.
SIGINT and SIGTERM stop new requests, drain active handlers and close the pool.

cmd/wallet wires the pool and probe routes into the shared httpx server lifecycle. internal/platform holds shared configuration,
logging and PostgreSQL connection code. The wallet owns accounts, transactions, entries
and the account_balances view in the configured PostgreSQL database.
cmd/migrate applies db/migrations independently of HTTP startup. SQL triggers
enforce posting. See [the ledger ER diagram](LEDGER.md#schema).

## Gateway
The [HTTP gateway](GATEWAY.md) calls auth and wallet through reusable local RPC connections. Redis independently protects gateway and backend auth work. Only wallet posts money and stores durable receipts.

## Planned
Wallet will add holds. Transfer will coordinate
sagas. Notification and webhook will consume events for independent deliveries.
Planned infrastructure includes a transactional outbox,
NATS JetStream, OpenTelemetry, Prometheus, Grafana, Jaeger, k6, GitHub Actions,
Kubernetes and Helm. See REFERENCE_PARITY.md for scope.

## Internal persistence

internal/ledger owns typed domain objects and transaction boundaries. Its store
accepts the shared pgxpool and uses internal/ledger/ledgerdb queries generated
by sqlc from db/queries and db/migrations. Database constraints remain authoritative.
The store is exercised by integration tests independently of wallet HTTP routing.
See [persistence](PERSISTENCE.md).

## Request path

The [shared platform](PLATFORM.md) applies request identification, security
headers, access logging, recovery, execution deadline and size checks before
wallet routing. The wallet owns ledger-to-HTTP error translation. Neither
ledger nor shared middleware imports the wallet executable. Business routes default to disabled.

In development or test, cmd/wallet can register internal/wallet handlers on
the same server. They use a verified subject and transport models. The
service checks ownership and delegates to internal/ledger and generated pgx
queries. PostgreSQL remains authoritative for posting and balances. See
[wallet boundaries](WALLET.md).

## Same-currency transfers
The wallet process serves POST /v1/transfers through internal/wallet and
internal/ledger. The transfer ID is the journal ID. One PostgreSQL transaction
coordinates both liabilities. The planned distributed transfer service remains
future work. See [lock ordering and recovery](TRANSFERS.md).

## Durable mutations
The wallet handler validates owner, route and typed input. The idempotency
package derives scoped identities. Ledger.Once serializes competing attempts
in PostgreSQL and binds the wallet service to the current transaction.
Only committed results enter the optional Redis cache. PostgreSQL verifies
every replay. See [IDEMPOTENCY.md](IDEMPOTENCY.md).

## Identity service

cmd/auth runs on port 8082 with independent configuration, keys, migrations and pool. internal/auth manages credentials and sessions. internal/platform/authn verifies JWTs offline for both services. The user UUID crosses the service boundary as a signed subject. See [auth schema](AUTHENTICATION.md) and [wallet trust boundary](AUTHORIZATION.md).

## Dual transport

[HTTP and gRPC](GRPC.md) share an auth service instance and pool inside cmd/auth. cmd/wallet shares the wallet service, ledger and optional Redis adapter between transports. Internal RPC adapters translate generated types at the boundary. Neither process calls the other to validate a bearer. gRPC health samples each local database. A listener failure stops the whole process. See [contract sources and evolution](PROTOBUF.md).
