# PayzappGo

A distributed payments engineering sandbox. **Never use real money, real customer
data or production credentials.** The foundation runs a wallet HTTP process and
PostgreSQL with a [double-entry ledger](docs/LEDGER.md). By default HTTP exposes only
liveness and readiness. The accounting demonstration runs in an isolated database.

## Run locally

Install Go 1.26.11 or later, GNU Make, Docker with Compose v2 or later, OpenSSL
and curl. From this checkout, in a POSIX-compatible shell, create a password once
for a new volume. Skip generation if .env already exists.

```sh
test -f .env || (umask 077 && echo "DB_PASSWORD=$(openssl rand -hex 32)" > .env)
set -a
. ./.env
set +a
go mod download
make infra-up
make migrate-up
make migrate-status
make run-wallet
```

Only source trusted, shell-compatible files. Compose reads .env automatically.
Go reads exported environment variables. Repeat the export step in each new shell.
See [.env.example](.env.example) for overrides. In a second terminal run

```sh
curl -i http://127.0.0.1:8081/healthz
curl -i http://127.0.0.1:8081/readyz
make check
# After exporting .env in this terminal
make test-integration
make test-ledger
```

Use Ctrl-C to stop the wallet and `make infra-down` to remove containers while
keeping the database volume. Run `make help` for individual checks.

The current stack is Go net/http, slog, pgxpool, PostgreSQL 17 and optional Redis 8.
See [architecture](docs/ARCHITECTURE.md), [deployment](docs/DEPLOYMENT.md),
[API](docs/API.md), [security](docs/SECURITY.md) and [progress](docs/PROGRESS.md).
Adapted from [payments](https://www.fiston.dev/code/payments.git) under MIT.
See [attribution](THIRD_PARTY_NOTICES.md) and [parity](docs/REFERENCE_PARITY.md).

## Ledger persistence

The internal Go store supports accounts, drafts, atomic posting, balances,
history and reversals. See [persistence](docs/PERSISTENCE.md) and the
[limitations register](docs/LIMITATIONS.md). With Docker and the exported
local environment, run `make sqlc-generate`, `make sqlc-check` and
`make test-store`. Generated Go is included for ordinary builds. The store
suite uses disposable PostgreSQL databases and enables race detection.

## HTTP platform

See [platform configuration](docs/PLATFORM.md) and [probe and error contracts](docs/API.md).
To correlate a request with its access log, run
`curl -i -H 'X-Request-ID: probe-04' http://127.0.0.1:8081/healthz`.
Use `LOG_FORMAT=json make run-wallet` for structured JSON logs.
Run `go test -race -count=1 ./internal/platform/... ./cmd/wallet` for focused tests.

## Local wallet sandbox
Follow the [wallet walkthrough](docs/WALLET.md) for opt-in loopback setup,
synthetic ownership and funding, history and duplicate investigation.
See [OpenAPI](api/wallet.v1.json). Run make test-wallet for isolated PostgreSQL
coverage and make smoke-wallet with Python 3 and Docker for disposable HTTP tests.

## Sandbox transfers
Use [the transfer walkthrough](docs/TRANSFERS.md) to move synthetic INR or USD
between customer wallets. Run make smoke-transfer for an isolated two-process
test. DEV_WALLET_API enables spending even when sandbox deposits are off.

## Required mutation keys
Every wallet POST requires Idempotency-Key, including creation. Use a random
UUID per intent and preserve it across retries with the original payload.
Run make migrate-up before enabling business routes. PostgreSQL migration 3
keeps the receipt and financial operation atomic even with Redis disabled.
Compose starts a Redis 8 cache on 127.0.0.1:16379. Set REDIS_ENABLED=true
to use it. See [replay and recovery](docs/IDEMPOTENCY.md) and run
make smoke-idempotency for the two-process disposable demonstration.

## Local authentication

Before enabling wallet business routes, follow [auth setup](docs/AUTHENTICATION.md) to initialize a separate database, generate local keys once and start auth on 127.0.0.1:8082. See [auth OpenAPI](api/auth.v1.json) and [wallet access](docs/AUTHORIZATION.md). Run `make smoke-auth` for an isolated two-service flow including JWT replay and concurrent spending. No email verification or real-money service is provided.

## Optional local RPC listeners

See [gRPC configuration and client examples](docs/GRPC.md) and [Protobuf workflow](docs/PROTOBUF.md). Both listeners default to disabled. For an isolated demonstration run `make smoke-grpc` with Go and Docker. The test builds race-enabled binaries, creates temporary databases, keys and containers, and exercises actual REST and gRPC clients. Run `make test-grpc` for focused tests. Ordinary builds use the included generated Go files.

## API gateway

Use the [gateway setup and route inventory](docs/GATEWAY.md) for local REST on port 8080. Start Redis before auth. Both gateway and auth require [distributed quotas](docs/RATE_LIMITING.md) independently of optional wallet caching. See [gateway OpenAPI](api/gateway.v1.json). Run `make smoke-gateway` for a disposable synthetic two-user exercise without changing the development ledger.
