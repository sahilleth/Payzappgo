# Architecture

## Running today
The host wallet process binds 127.0.0.1:8081. Its standard HTTP mux answers
liveness directly. Readiness acquires a pgxpool connection and pings PostgreSQL
through 127.0.0.1:15432 routed to container port 5432. A named volume stores data.
The pool connects on demand, allowing startup and recovery during database outages.
SIGINT and SIGTERM stop new requests, drain active handlers and close the pool.

cmd/wallet owns lifecycle and routing. internal/platform holds shared configuration,
logging and PostgreSQL connection code. The wallet owns accounts, transactions, entries
and the account_balances view in the configured PostgreSQL database.
cmd/migrate applies db/migrations independently of HTTP startup. SQL triggers
enforce posting. See [the ledger ER diagram](LEDGER.md#schema).

## Planned
The REST gateway will route authenticated requests. Auth will manage identities
and JWTs. Wallet will expose ledger operations and add holds. Transfer will coordinate
sagas. Notification and webhook will consume events for independent deliveries.
Planned infrastructure includes sqlc, Redis, gRPC/Protobuf, a transactional outbox,
NATS JetStream, OpenTelemetry, Prometheus, Grafana, Jaeger, k6, GitHub Actions,
Kubernetes and Helm. See REFERENCE_PARITY.md for scope.
