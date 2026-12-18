# Local API gateway

The gateway serves HTTP on 127.0.0.1:8080. It loads only the public verification key, opens two reusable generated gRPC clients and a Redis admission client, and has no SQL pool or ledger operations. Use only synthetic credentials on a trusted host. Local plaintext does not authenticate the listening process. An attacker controlling a local port could intercept credentials.

## Run

Prepare the two databases and signing material with [auth setup](AUTHENTICATION.md). Reuse existing keys. Run make infra-up, make migrate-up, make auth-db-init and make auth-migrate-up as needed. Start these commands separately, with trusted local settings exported. Supply the private key only to auth. The gateway needs no DB credentials.

```sh
AUTH_GRPC_ENABLED=true GRPC_ALLOW_PLAINTEXT=true make run-auth
DEV_WALLET_API=true WALLET_AUTH_MODE=jwt SANDBOX_FUNDING=true WALLET_GRPC_ENABLED=true GRPC_ALLOW_PLAINTEXT=true make run-wallet
GATEWAY_ALLOW_PLAINTEXT=true make run-gateway
curl -i http://127.0.0.1:8080/readyz
```

GATEWAY_HTTP_HOST and GATEWAY_HTTP_PORT select the local listener. GATEWAY_AUTH_GRPC_ADDR and GATEWAY_WALLET_GRPC_ADDR default to 127.0.0.1:9082 and 127.0.0.1:9081. Configure distinct literal loopback targets. Development and test alone permit explicit plaintext. No DNS, HTTP upstream proxy, TLS downgrade or runtime target selection. GRPC_REQUEST_TIMEOUT defaults to 5s for dialing and calls. Failure to connect at startup exits. Once connected, channels reconnect after backend restart. GATEWAY_REQUEST_TIMEOUT and GATEWAY_SHUTDOWN_TIMEOUT override shared HTTP budgets. See [.env.example](../.env.example) and [quotas](RATE_LIMITING.md).

## Routes

See [OpenAPI](../api/gateway.v1.json) for payloads and response headers. All application paths start with /v1. Only the first three are public. Omit Authorization on public routes. Protected routes require one Bearer access JWT.

| Method and path after /v1 | RPC | Success |
|---|---|---|
| POST /auth/register | Register | 201 profile |
| POST /auth/login | Login | 200 credentials |
| POST /auth/refresh | Refresh | 200 replacement |
| GET /auth/me | GetMe | 200 profile |
| POST /auth/logout | Logout | 204 |
| POST /auth/logout-all | LogoutAll | 204 |
| POST /wallets | CreateWallet | 201 wallet and Location |
| GET /wallets | ListWallets | 200 owned wallets |
| GET /wallets/{id} | GetWallet | 200 wallet |
| GET /wallets/{id}/balance | GetBalance | 200 posted balance |
| POST /wallets/{id}/deposits | Deposit | 201 sandbox journal movement |
| GET /wallets/{id}/transactions | ListTransactions | 200 posted history or reference investigation |
| POST /transfers | Transfer | 201 posted transfer |

Strict JSON bodies are capped at 8192 bytes or the smaller shared limit. Logout accepts no body. Duplicate and unknown fields are rejected. Only history accepts query parameters. Use limit (1–100, default 20) and opaque cursor or use reference alone. UUID paths use canonical lowercase nonzero identifiers. JSON amounts are exact int64 minor units. Clients need lossless integer parsing above 2^53−1. Typed response conversion preserves timestamps and flattens RPC Money into the existing currency and integer fields. No raw Protobuf JSON serialization.

Gateway verifies Ed25519 tokens before user quotas and RPC calls. Backends verify them again. Wallet derives the owner from the subject and permits a different valid recipient. Identity override headers are rejected. Only the validated Bearer value, request ID and financial idempotency key are propagated. No cookies or forwarding headers. Omit X-Request-ID to generate one or supply one valid 1–64 character identifier using letters, digits, underscore or hyphen. Invalid and duplicate supplied IDs receive 400 with a safe replacement correlation ID.

Supply exactly one Idempotency-Key on every wallet or transfer POST, 1–128 URL-safe letters, digits, underscores or hyphens. Omit it elsewhere. The wallet RPC reuses the v1 receipt and canonical fingerprint. A replay preserves the transaction ID and returns Idempotency-Replayed true. A different payload returns 409 IDEMPOTENCY_KEY_REUSED. No inbound request is automatically replayed. For a timeout, disconnect or COMMIT_UNKNOWN, investigate the original reference and use only the original payload and key for recovery. Never infer rollback from a canceled call. Sign in again after losing a refresh response.

## HTTP behavior

Unknown paths return 404. Unsupported methods including application HEAD return 405. Probes permit GET and HEAD. OPTIONS on known routes performs no business call. Set GATEWAY_ALLOWED_ORIGINS to comma-separated exact HTTP(S) origins without paths. Empty disables cross-origin access. Disallowed origins receive 403. Preflight checks route methods and Authorization, Content-Type, Idempotency-Key and X-Request-ID. Vary covers origin and preflight headers. Exposed headers are X-Request-ID, Retry-After, Idempotency-Replayed and Location. No wildcard credentials, HSTS or proxy trust.

Only recognized payzappgo ErrorInfo reasons enter the HTTP catalog. Public messages come from httpx. Auth credentials, expiry, refresh and revocation errors use 401, forbidden and disabled use 403, privacy-preserving absence 404, duplicate and transaction conflicts 409, validation and insufficient funds 422, actual throttles 429, unknown commit and internal failures 500, unavailable 503 and deadlines 504. Unstructured gRPC InvalidArgument, Unauthenticated, PermissionDenied, NotFound, AlreadyExists, Aborted, Unavailable and Canceled map to 400, 401, 403, 404, 409, 409, 503 and 504 respectively. Bare ResourceExhausted maps to 503 because quota exhaustion is unconfirmed. Other diagnostics are hidden. Logs carry static routes, request IDs, status, duration, target service and admission or error classification.

GET /healthz reflects the process. GET /readyz checks Redis and both aggregate gRPC health services within two seconds or the shorter request budget. Readiness may fail while unrelated routes still work. Auth readiness now requires Redis. Wallet readiness remains independent of its optional cache. SIGINT and SIGTERM withdraw readiness and drain accepted HTTP calls. On expiry the server closes active connections, cancels work and closes the RPC channels and Redis pool. Use Ctrl-C in each service shell. make infra-down preserves volumes.

## Verification

Run make test-gateway, make test-rate-limit, make test-gateway-integration, make test-gateway-concurrency and make smoke-gateway. The last three repeat the same full network fixture. Each builds race-enabled gateway, wallet and auth executables and starts isolated PostgreSQL 17 and Redis 8. Keys are cleared only inside the disposable fixture between policy experiments.

### Chunk 10 network evidence

Baseline 36bdaad97855f1290eb137bbcadef4e2e61e24eb. The race-enabled TestGateway fixture used two gateways and two auth processes for contention and a separate gateway for deadline and force-stop checks. No unexpected outcomes in the passing run. These are bounded functional results.

| Scenario | Calls and admission | Independent evidence |
|---|---|---|
| A and J | 100 profile requests with varying forged forwarding headers, 20 admitted, 80 HTTP 429 with Retry-After | Redis had one peer key and one read key at 20 |
| B | 30 requests per subject, each 10 admitted and 20 rejected | Two read keys |
| C | One successful refresh, one replacement-token read rejected | Same subject remained at quota |
| D | 16 login attempts split across two gateways and direct auth HTTP and RPC. Four credential failures and 12 quota rejections | Redis stored one normalized unknown-account counter at 4 alongside Alice and Bob |
| E | Mutation capacity 500. All 100 admitted, one original and 99 replays with one ID | One new journal and receipt |
| F | All 100 admitted, 50 distinct postings and 50 insufficient-funds responses | Sender spent exactly 100000 |
| G | Original from E replayed directly by REST and RPC and via gateway after token rotation. One changed amount rejected with 409 | Same ID, zero additional postings |
| H | One paused-Redis financial call and eight stopped-Redis financial calls across gateways returned 503. Gateway and direct login each returned 503. Replay recovered after restart | Unchanged final ledger |
| I | One admitted lock wait timed out with 504, one forced disconnect during lock wait, one valid execution after unlock | pg_blocking_pids cleared before lock release. No interim receipt or journal |

Cumulative SQL results in INR minor units follow. Receipts include two wallet creations. The opening sandbox deposit of 102000 debited the platform funding asset and credited Alice.

| Checkpoint | Alice | Bob | Journals | Entries | Receipts | Debits | Credits |
|---|---:|---:|---:|---:|---:|---:|---:|
| E, G and I before unlock | 101000 | 1000 | 2 | 4 | 4 | 103000 | 103000 |
| I after unlock | 100000 | 2000 | 3 | 6 | 5 | 104000 | 104000 |
| F, outage recovery and restart | 0 | 102000 | 53 | 106 | 55 | 204000 | 204000 |

Every journal was posted with two balanced entries. Authentication SQL showed two users, two sessions, four refresh records and two consumed tokens. Logout and logout-all reduced active tokens from two to zero and revoked both families. The network fixture checks auth, wallet and PostgreSQL stop and recovery, probe behavior, Redis interruption, gateway restart, log correlation, credential redaction, owner rejection, changed fingerprints, forged or invalid credentials and signal shutdown. See [limitations](LIMITATIONS.md) for remaining risks.

### Reproduction and regressions

The final combined command was `go test -race -count=1 -tags=grpcintegration,gatewayintegration -timeout=300s -v ./internal/grpctest` after make smoke-gateway. Check `go version -m` on bin/gateway, bin/auth and bin/wallet for -race=true. See [timings](PROGRESS.md#chunk-10-verification). TestLimits checked one-second expiration, replenishment, cancellation, independent policies and client cleanup. In the network test the third registration and refresh exhausted shared test quotas of two across gateway and direct transports. The harness resets isolated read keys between A and B and after C, and clears the disposable refresh window after checking rejection. The 500-request mutation quota and 1000-request peer quota apply only to the network workload.

### Pre-commit verification

The three gateway targets passed in 28.51s, 29.17s and 28.45s. The combined
race-enabled network suite passed in 52.637s. Build metadata confirmed
`-race=true` on all three services. Across two gateways the 20-call policy
admitted 20 of 100 attempts. All 80 throttled responses included Retry-After.
TestLimits verified a one-second retry interval and replenishment after
expiration. All three OpenAPI documents validated. Both development databases
remained empty. See [Redis pressure evidence](LIMITATIONS.md#chunk-10-pre-commit-redis-eviction-evidence)
for the shared cache eviction risk.
