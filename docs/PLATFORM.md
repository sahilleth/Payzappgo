# Shared HTTP platform

The wallet uses Go net/http and slog. internal/platform/config validates process
settings, logging owns the structured output and context correlation, postgres
creates a lazy pgx pool, and httpx owns HTTP middleware, the public error catalog,
JSON and server lifecycle. cmd/wallet wires these components, defines the two
probe routes and delegates ledger error translation to internal/wallet.

## Configuration reference

Go reads exported variables. Source a trusted .env as described in README.
Invalid settings report variable names and requirements without submitted values.
All durations are positive Go durations. Ports are integers from 1 through 65535.

| Variables | Defaults | Rules |
|---|---|---|
| APP_NAME, APP_ENV | wallet, development | Short identifier and development, test, staging or production |
| HTTP_HOST, HTTP_PORT | 127.0.0.1, 8081 | Hostname or IP and port |
| LOG_LEVEL, LOG_FORMAT | info, text in development and json elsewhere | debug, info, warn or error and text or json |
| READ_HEADER_TIMEOUT, READ_TIMEOUT | smaller of 5s and read timeout, 5s | Header budget cannot exceed read budget |
| REQUEST_TIMEOUT, WRITE_TIMEOUT | smaller of 8s and roughly 75% of write budget, 10s | DB_TIMEOUT < REQUEST_TIMEOUT < WRITE_TIMEOUT |
| IDLE_TIMEOUT, SHUTDOWN_TIMEOUT | 60s, 10s | Keep-alive and drain budgets |
| MAX_BODY_BYTES | 1048576 | 1 to 16777216 |
| MAX_HEADER_BYTES | 32768 | 1 to 1048576, passed to http.Server.MaxHeaderBytes |
| DB_HOST, DB_PORT | 127.0.0.1, 15432 | PostgreSQL host and port |
| DB_NAME, DB_USER | payzappgo, payzappgo | Simple identifiers |
| DB_PASSWORD | Required | Nonblank, never log |
| DB_SSLMODE | disable | Only local development/test allows disable. Otherwise require verify-full |
| DB_TIMEOUT | 2s | Connect timeout and readiness ping deadline |
| DB_MIN_CONNS, DB_MAX_CONNS | 0, 8 | Minimum from zero to maximum, maximum from 1 to 1000 |
| DB_MAX_IDLE, DB_MAX_LIFETIME | 15m, 1h | Pool idle and lifetime limits |

## Request execution order

1. RequestID validates a single X-Request-ID using ASCII letters, digits,
   underscores and hyphens, 1–64 characters. Missing, multiple or invalid values
   get a fresh UUID. The response header and RequestIDFrom(ctx) carry the selected
   ID. Use context propagation for downstream work. IDs are caller-controlled
   correlation metadata, never authentication, uniqueness or idempotency evidence.
2. Security sets no-store, nosniff, no-referrer and DENY on application responses.
3. AccessLog records the first final status, bytes accepted by Write, duration,
   standard method or OTHER and matched route template or unmatched. Empty
   responses default to 200. The duration is nanoseconds in JSON. Use
   http.NewResponseController for optional operations such as flushing.
4. Recover catches handler panics on the serving goroutine. It emits a static
   diagnostic with the commitment flag. Before commitment it writes the generic
   500 envelope. After commitment it aborts through http.ErrAbortHandler to avoid
   a misleading complete response. Deliberate aborts propagate unchanged.
5. Deadline derives a child context for body processing and handler work.
   Propagate it to all database calls. The handler runs synchronously. Late writes
   are suppressed and a 504 is sent after return if no final response started.
   Already committed streams abort. Parent cancellation aborts without a new
   response. Access logs use 499 as a local marker for uncommitted aborts.
   A deadline cannot forcibly interrupt non-cooperative work or a blocked read.
   Read and write timeouts separately bound transport I/O.
6. Limit checks declared size and uses MaxBytesReader for bounded buffering,
   including unknown lengths, before invoking the handler. Routes ignoring the
   body also enforce the limit. Large streaming uploads need a different design.
7. Wallet routes assign only static patterns. No handler logs raw paths, query
   strings, request bodies, cookies, authorization or forwarding headers.

Request-aware code uses the logger's Context methods. Use fixed messages and
reviewed structured fields only. The slog handler drops unapproved attributes
and redacts the error field. It cannot sanitize secrets interpolated into
messages or approved field values. Never pass raw errors or arbitrary paths.
HTTP parser failures before dispatch may use net/http responses without the
application envelope, headers or ID. Transport diagnostics use a static message.

## JSON and errors

DecodeJSON accepts application/json with UTF-8, one nonempty JSON document
whose top level is an object, and rejects unknown fields on typed structs,
invalid UTF-8 and trailing content. Empty bodies and malformed JSON return
400. UseNumber avoids float conversion for dynamic values. Use integer minor
units in typed financial fields and enforce business validation separately.
WriteJSON encodes before commitment and suppresses bodies for HEAD, 204 and 304.
See [API](API.md) for the response contract and ledger mapping.

## Lifecycle and checks

SignalContext listens for SIGINT and SIGTERM. Run binds before reporting startup.
Readiness checks the shutdown context before and after a bounded database ping.
On cancellation the server closes listeners and lets in-flight handlers finish.
Request contexts remain independent of the drain signal. Shutdown timeout forces
connection closure. The wallet closes the pool when Run returns. Serve's normal
ErrServerClosed is expected. The server does not require a startup database ping.

Run `go test -race -count=1 ./internal/platform/... ./cmd/wallet` and
`make check`. With Docker running and local configuration exported, run
`make sqlc-check`, `make test-integration`, `make test-ledger`,
`make test-store` and `make migrate-status`. See DEPLOYMENT.md for runtime
checks and LIMITATIONS.md for future work.

## Wallet overrides
DEV_WALLET_API and SANDBOX_FUNDING are false by default. See WALLET.md for
loopback and environment checks. JSON decoding rejects duplicate keys including
case variants and escaped equivalents. After MarkMutation, an expired deadline
before response commitment yields 500 COMMIT_UNKNOWN instead of the ordinary
504. An already committed response cannot be rewritten.

## RPC support

grpcx.Run binds both sockets, registers application and health services and coordinates shutdown. The unary interceptor shares HTTP correlation validation and authn.Authenticate. The client constructs a fresh metadata allowlist. [RPC configuration](GRPC.md) includes limits, defaults and failure behavior.
