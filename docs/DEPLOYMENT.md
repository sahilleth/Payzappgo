# Local deployment

Follow the [README](../README.md) password setup and export steps. Ensure host
ports 15432 and 8081 are available. Override DB_PORT in the exported environment
and .env together if needed. Database name, user and password initialize only
on first boot. Changing .env does not rotate credentials in an existing volume.

1. Run `docker compose config >/dev/null` to validate without printing credentials.
2. Run `docker compose up -d` and `docker compose ps`. Wait for healthy or use
   `make infra-up` which waits for the health check.
3. Run `make test-integration`. The integration build tag isolates this test from
   unit tests. It uses a separate pool, pings, runs SELECT 1 and tests cancellation.
   It accepts only 127.0.0.1 in test or development and makes no schema or data changes.
4. Run `go build -o bin/wallet ./cmd/wallet` and `./bin/wallet` in the exported shell.
   Check both probes as in README.
5. On a dedicated local stack, stop PostgreSQL with `docker compose stop postgres`.
   Expect health 200 and readiness 503. Run `docker compose up -d --wait` and
   retry readiness until 200 without restarting the wallet.
6. Send SIGTERM to the wallet PID or use Ctrl-C. Expect the drain and shutdown
   messages. Use `make infra-down` when finished. The named volume persists.

No production deployment is provided.

## Schema administration

From the project root with the trusted local variables exported, run
`make migrate-up` and `make migrate-status`. The local runner uses 127.0.0.1,
DB_PORT (15432 by default) and DB_NAME. Version 3 should report dirty=false.
A repeated up is safe. If dirty, stop writes and inspect schema, backups and
database diagnostics before repair. Never force the version blindly.

Use `make test-ledger` with a local role able to connect to postgres and create
databases. It creates a random ledger_test_ database from template0 and drops
only that database after closing its pools. An interrupted process may leave a
test database behind. Verify ownership before any cleanup.

Down removes one migration and destroys its data. Back up first. Only on a
disposable database, explicitly set DB_NAME to that database and run
`CONFIRM_DOWN="drop-${DB_NAME:?}" make migrate-down`. The test suite exercises
the same runner. Development received only the forward migration.

## Persistence changes

Run `make migrate-create name=descriptive_name` to reserve the next six-digit
version and create empty up/down files. Use a lower-case identifier. Complete
and review both scripts before running migrations. Exclusive creation prevents
overwrites. Apply forward migrations with `make migrate-up` and require
`make migrate-status` to report version=2 dirty=false for Chunk 03.
Run `make sqlc-generate`, `make sqlc-check` and `make test-store` as described
in PERSISTENCE.md. The store tests share the isolated ledger harness.

## HTTP runtime verification

See PLATFORM.md for budgets, pool settings and defaults. Start the compiled
wallet with LOG_FORMAT=json. Wait for the listening event. Match X-Request-ID
from a probe to the structured access event. Check JSON 404 for an unknown
path and 405 with Allow for POST /healthz.

For failure testing use a separate disposable PostgreSQL 17 container with
temporary storage and a fixed unused loopback port. Point a separate wallet
process at it. Stop and restart only this container, checking readiness
200/503/200 and liveness 200 throughout. To verify draining, begin a readiness
GET with Expect: 100-continue and a one-byte body. Wait for 100 Continue,
send SIGTERM, wait for the drain log and finish the body. Expect 503, then
clean exit. Remove only the temporary container.

## Optional local wallet routes
Use [WALLET.md](WALLET.md) after make migrate-up. Both switches default off.
Run make test-wallet with local database settings. Run make smoke-wallet with
Python 3 and Docker to build and exercise the executable against its own
temporary PostgreSQL 17 container. The script removes that container on exit.
Never enable these routes behind a proxy or on a shared host.

## Transfer checks
Follow [TRANSFERS.md](TRANSFERS.md) for setup. MAX_TRANSFER_MINOR defaults
to 100000000 and may be lowered to 1. Use make test-transfer and make
test-transfer-concurrency with exported local credentials. make smoke-transfer
builds a race-enabled wallet executable and uses its own temporary PostgreSQL
container. Rebuild normally with go build -o bin/wallet ./cmd/wallet for
local use after the race run.

## Local Redis and migration 3
Check 16379 for existing listeners before make infra-up. If occupied, use
a free REDIS_PORT in .env and export it. Compose binds to 127.0.0.1 only.
Set REDIS_ENABLED=true to opt into client caching. REDIS_HOST must be a
literal loopback IP. REDIS_DB accepts 0–15. REDIS_PASSWORD accepts empty or
16–128 URL-safe letters, digits, underscores and hyphens. REDIS_DIAL_TIMEOUT,
REDIS_READ_TIMEOUT and REDIS_WRITE_TIMEOUT each default to 100ms and must
be positive and at most one second. IDEMPOTENCY_CACHE_TTL defaults to 15m.
Run make migrate-up and make migrate-status before starting the API.
Version 3 refuses down on populated results. Use make smoke-idempotency to
simulate cache interruption without disrupting development. make infra-down
stops both services and keeps the PostgreSQL volume.

## Auth on port 8082

Follow [local setup](AUTHENTICATION.md) before enabling wallet routes. Provision payzappgo_auth with make auth-db-init, apply make auth-migrate-up and check make auth-migrate-status (1, clean). Keep wallet version 3. Use make auth-keys only with new destinations. Both service shells need matching issuer, audience, key ID and verification file. Keep signing material with auth. Check both probes on each port. Use disposable databases for rollback tests.

## Optional RPC

Ensure loopback ports 9081 and 9082 are free or assign unique WALLET_GRPC_PORT and AUTH_GRPC_PORT values. Follow [dual listener startup](GRPC.md) in two separate terminals. Use make smoke-grpc for an isolated network check instead of injecting outages into the development stack. Ctrl-C drains both listeners. Stop both processes before changing keys.

## Local gateway

Follow [gateway setup](GATEWAY.md#run). Start Redis and PostgreSQL first, then auth and wallet with explicit local RPC enablement, then the gateway. Redis on the shared loopback address is mandatory for auth and gateway regardless of REDIS_ENABLED. Deploy matching [quota settings](RATE_LIMITING.md) to each replica. Never expose internal HTTP or RPC listeners publicly. The gateway needs verification material only.
