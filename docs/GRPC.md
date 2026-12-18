# Local gRPC services

Both executables keep HTTP and optionally serve unary gRPC on separate TCP
listeners. Each process shares its PostgreSQL pool, business service and
shutdown signal across transports. Wallet shares the optional Redis client.
Auth shares Argon2 permits, a local 20-login budget and [Redis admission](RATE_LIMITING.md). The [gateway](GATEWAY.md) calls the same unary methods. No distributed transfer coordination or streaming financial writes are involved.

## Running locally

Complete [auth setup](AUTHENTICATION.md) first. Use synthetic credentials
on a trusted isolated machine. Export the trusted .env in each shell. Start
one process per shell, stopping any previous instance on the same ports.

```sh
AUTH_GRPC_ENABLED=true GRPC_ALLOW_PLAINTEXT=true make run-auth
```

```sh
DEV_WALLET_API=true SANDBOX_FUNDING=true WALLET_AUTH_MODE=jwt \
WALLET_GRPC_ENABLED=true GRPC_ALLOW_PLAINTEXT=true make run-wallet
```

| Settings | Default and bounds |
|---|---|
| AUTH_GRPC_ENABLED, WALLET_GRPC_ENABLED | false, separate per process |
| AUTH_GRPC_HOST, AUTH_GRPC_PORT | 127.0.0.1, 9082 |
| WALLET_GRPC_HOST, WALLET_GRPC_PORT | 127.0.0.1, 9081 |
| GRPC_ALLOW_PLAINTEXT | false, explicit true required |
| GRPC_TLS_ENABLED, GRPC_REFLECTION_ENABLED | false, true rejected |
| GRPC_MAX_RECV_BYTES | 16384, 256 through 1048576 |
| GRPC_MAX_SEND_BYTES | 131072, 4096 through 1048576 |
| GRPC_REQUEST_TIMEOUT, GRPC_SHUTDOWN_TIMEOUT | 5s each, positive through 1m |

Only literal loopback development or test listeners are allowed. Wallet
requires JWT mode and enabled business routes. The HTTP defaults remain
8081 for wallet and 8082 for auth. Both sockets are acquired before serving.
Do not publish, forward or tunnel the listeners. Plaintext exposes credentials
to anyone able to observe traffic. The client cannot authenticate a local
listener. Use only explicitly configured trusted endpoints. TLS flags or
certificate paths fail closed. Production transport, mTLS and certificate
rotation belong to Chunk 21. Reflection stays disabled even in development.
Use the [local descriptors](PROTOBUF.md) with grpcurl v1.9.4 if desired.

```sh
go run github.com/fullstorydev/grpcurl/cmd/grpcurl@v1.9.4 \
  -plaintext -import-path api/proto -proto payzappgo/auth/v1/auth.proto \
  -d @ 127.0.0.1:9082 payzappgo.auth.v1.AuthService/Login
```

Supply a synthetic email and password JSON document on stdin. This command
prints credentials. Use a private terminal without tracing or log capture.
For a protected read, export ACCESS_TOKEN to that short-lived synthetic token
and use grpcurl's header expansion to keep the value out of the argument list.

```sh
go run github.com/fullstorydev/grpcurl/cmd/grpcurl@v1.9.4 \
  -plaintext -expand-headers -H 'authorization: Bearer ${ACCESS_TOKEN}' \
  -import-path api/proto -proto payzappgo/wallet/v1/wallet.proto \
  -d '{}' 127.0.0.1:9081 payzappgo.wallet.v1.WalletService/ListWallets
```

## Method inventory

| Service and method | Required input | Output |
|---|---|---|
| AuthService.Register | Email and password | Profile |
| AuthService.Login | Email and password | Access and refresh credentials |
| AuthService.Refresh | Single-use opaque refresh token | Rotated pair |
| AuthService.GetMe | Bearer | Live profile |
| AuthService.Logout | Bearer | Empty, current session revoked |
| AuthService.LogoutAll | Bearer | Empty, all owned sessions revoked |
| WalletService.CreateWallet | Bearer, key, name, currency | Wallet |
| WalletService.ListWallets | Bearer | Subject's wallets |
| WalletService.GetWallet | Bearer, wallet ID | Wallet |
| WalletService.GetBalance | Bearer, wallet ID | Posted balance |
| WalletService.Deposit | Bearer, key, wallet ID, money, reference, funding enabled | Posted movement |
| WalletService.Transfer | Bearer, key, source and destination, money, reference | Transfer receipt |
| WalletService.ListTransactions | Bearer, wallet ID and pagination or reference | Posted movements and next cursor |

See [the compiled-client exercise](../internal/grpctest/network_test.go)
for runnable generated-client examples of every operation. This abbreviated
Go sequence uses the auth and wallet v1 packages as a and w, common v1 as c.
The caller provides two trusted configs, synthetic credentials, a valid
recipient wallet, unique references and stable random keys. Check every
error before proceeding, including cleanup in the enclosing function.

```go
authConn, err := grpcx.DialLocal(ctx, authConfig.RPC)
if err != nil { return err }
defer authConn.Close()
walletConn, err := grpcx.DialLocal(ctx, walletConfig.RPC)
if err != nil { return err }
defer walletConn.Close()
auth := a.NewAuthServiceClient(authConn)
wallet := w.NewWalletServiceClient(walletConn)
_, err = auth.Register(ctx, &a.RegisterRequest{Email: email, Password: password})
if err != nil { return err }
login, err := auth.Login(ctx, &a.LoginRequest{Email: email, Password: password})
if err != nil { return err }
pair := login.Credentials
call := func(key string) context.Context { return grpcx.WithCall(ctx, pair.AccessToken, key) }
created, err := wallet.CreateWallet(call(createKey), &w.CreateWalletRequest{Name: "Sample", Currency: "INR"})
if err != nil { return err }
id := created.Wallet.Id
_, err = wallet.Deposit(call(depositKey), &w.DepositRequest{
    WalletId: id, Amount: &c.Money{AmountMinor: 10000, Currency: "INR"}, Reference: fundingRef})
if err != nil { return err }
req := &w.TransferRequest{SourceWalletId: id, DestinationWalletId: recipient,
    Amount: &c.Money{AmountMinor: 2500, Currency: "INR"}, Reference: transferRef}
first, err := wallet.Transfer(call(transferKey), req)
if err != nil { return err }
rotated, err := auth.Refresh(ctx, &a.RefreshRequest{RefreshToken: pair.RefreshToken})
if err != nil { return err }
pair = rotated.Credentials
replay, err := wallet.Transfer(call(transferKey), req)
if err != nil { return err }
if first.TransferId != replay.TransferId { return errors.New("receipt mismatch") }
_, err = wallet.GetBalance(call(""), &w.GetBalanceRequest{WalletId: id})
if err != nil { return err }
_, err = auth.Logout(call(""), &a.LogoutRequest{})
return err
```

## Boundary and execution order

The server limits connections to 128, concurrent streams per connection to
128, metadata to 16 KiB, connection establishment to five seconds and idle
connections to two minutes. Keep send budgets large enough for history pages.
A response size error can follow a committed mutation.

1. Accept one x-request-id matching [A-Za-z0-9_-] with length 1–64. Generate
   a UUID for absent, malformed or repeated values. Return it in initial
   metadata and attach the same logging context used by HTTP.
2. Limit execution to the earlier caller or server deadline. Install panic
   recovery, safe error translation and completion logging before dispatch.
3. Reject owner selectors. Allow public Register, Login and Refresh plus
   health checks. Other registered unary methods require exactly one
   authorization value with Bearer and a valid Ed25519 access token.
   Unregistered methods return Unimplemented.
4. Use the same typed principal and wallet ownership checks as HTTP. The
   subject owns the source. A different owner can receive funds. Logout
   prevents refresh but an offline wallet accepts existing access JWTs until
   expiry plus skew. The HTTP test selector cannot enable wallet RPCs.
5. Validate typed input and mutation metadata, execute and translate. Logs
   include service, method, request ID, status, safe outcome and duration.
   No raw metadata, payload, panic, credentials or SQL causes are logged.

## Errors and recovery

Application errors carry google.rpc.ErrorInfo with domain payzappgo and the
stable reason. Framework errors such as early transport cancellation, size
rejection and unknown methods can arrive without application details.

| REST | Reason | gRPC |
|---|---|---|
| 400 / 422 | INVALID_REQUEST, VALIDATION_FAILED | InvalidArgument |
| 401 | AUTH_REQUIRED, INVALID_TOKEN, TOKEN_EXPIRED, INVALID_CREDENTIALS, INVALID_REFRESH_TOKEN, REFRESH_TOKEN_REUSED, SESSION_REVOKED | Unauthenticated |
| 403 | FORBIDDEN, ACCOUNT_DISABLED | PermissionDenied |
| 404 | NOT_FOUND including protected identities | NotFound |
| 409 | EMAIL_ALREADY_REGISTERED, CONFLICT, IDEMPOTENCY_KEY_REUSED | AlreadyExists |
| 409 | Exhausted transaction conflict, RPC reason TRANSACTION_CONFLICT | Aborted |
| 422 | INSUFFICIENT_FUNDS | FailedPrecondition |
| 429 / 413 | RATE_LIMITED or transport size limit | ResourceExhausted |
| 503 | SERVICE_UNAVAILABLE | Unavailable |
| 504 | REQUEST_TIMEOUT | DeadlineExceeded |
| Client disconnect | CANCELED | Canceled |
| 500 | COMMIT_UNKNOWN | Unknown |
| 500 | INTERNAL_ERROR, unexpected error or handler panic | Internal |
| 405 / 415 | HTTP method and media checks | RPC dispatch and wire decoding apply |

CreateWallet, Deposit and Transfer require one idempotency-key of 1–128 ASCII
letters, digits, underscores or hyphens. Use a fresh random key per intent.
Both transports build the same typed Go input, owner UUID, resource and
operation (create, deposit, transfer). Store.Once claims the key before
account locks, executes once and saves the original v1 JSON inside the same
PostgreSQL transaction. Both new and replayed RPC responses decode those bytes
into domain structs and then typed replies. Existing HTTP receipts retain
their original representation. Replays set idempotency-replayed to true.
Different payloads under the same scope conflict. Redis requires database
verification on hits and remains optional.

Reuse one connection per trusted endpoint. DialLocal bounds readiness and
each unary call, strips unrelated outgoing metadata, forwards a validated
correlation ID and accepts explicit WithCall credentials. Disable resolver
service configs and configured retries. The transport can still transparently
retry work that never reached application code under [gRPC retry semantics](https://grpc.io/docs/guides/retry/).
Callers may retry reads within their original deadline. A timeout, cancellation,
panic or lost response gives no proof of rollback. Investigate financial
outcomes by reference and retry only with the same user, key and payload.
Never automatically repeat a refresh. Sign in again after response loss.

## Health and shutdown

The standard [health service](https://grpc.io/docs/guides/health-checking/)
exposes public Check, List and Watch on loopback. The empty service name and
registered service share status. A bounded PostgreSQL check samples readiness
every 500 ms. Snapshot status can lag by a check interval and database timeout.
Redis loss does not affect readiness. HTTP /healthz remains independent.
SIGINT or SIGTERM publishes NOT_SERVING and drains HTTP and RPC concurrently.
GracefulStop waits for active work. Stop interrupts open connections after
the configured limit, including Watch streams. Database pools close after
the coordinated run returns. Cancellation remains cooperative in application code.

## Reproduce the checks

```sh
make test-grpc
make test-grpc-integration
make test-grpc-concurrency
make smoke-grpc
```

The focused target runs platform, auth and wallet tests under race detection.
The three network targets each run the full linked scenario on a fresh fixture
so account balances, journal counts and reuse history are reproducible. They
build race-enabled executables, use isolated keys and randomized literal
loopback ports and remove their own containers and volumes on cleanup.
Only the newly created container IDs receive stop or start commands. Each
container keeps its assigned host port across restart. No development data
is needed for the network suite. Run the separate sqlc checks and existing
integration targets with the trusted local .env exported.

### Financial evidence

One deposit of 106000 INR minor units followed by two 1000 transfers leaves
104000 and 2000. Each transfer was replayed through the other transport.
A further rotated-token replay returned the same journal ID. Rows below use
execution order and cumulative values from independent PostgreSQL queries.
Every snapshot had zero invalid journals. Debit and credit totals include
funding. Receipts also include two wallet creations.

| Run | Requests and outcome | Sender / recipient after | Journals / entries / receipts | Debits = credits |
|---|---|---|---|---:|
| Setup | REST and RPC originals plus replays | 104000 / 2000 | 3 / 6 / 5 | 108000 |
| A | 100 RPC, 1 original and 99 replays | 103000 / 3000 | 4 / 8 / 6 | 109000 |
| C | 50 REST and 50 RPC, 1 original and 99 replays | 102000 / 4000 | 5 / 10 / 7 | 110000 |
| D | Both changed amounts conflicted with C | 102000 / 4000 | 5 / 10 / 7 | 110000 |
| G | 50 per wallet process, 1 original and 99 replays | 101000 / 5000 | 6 / 12 / 8 | 111000 |
| F | 1 deadline while blocked, then 1 confirmed execution | 100000 / 6000 | 7 / 14 / 9 | 112000 |
| B | 100 distinct RPCs, 50 posted and 50 insufficient | 0 / 106000 | 57 / 114 / 59 | 212000 |

F held a real account lock, observed the waiter through pg_blocking_pids
and confirmed its disappearance before unlocking. After the 1.2s deadline
there were still six journals and eight receipts. Only the subsequent valid
call changed balances. All scenarios conserved the 106000 customer minor units.
After Redis outage, database restart and service restarts the final SQL snapshot
remained unchanged. No unexpected failures occurred in the successful runs.

### Identity, security and lifecycle evidence

Counts are users, families, token digests, consumed, active and revoked
families. Mixed registration and login plus one rotation produced
2/2/3/1/2/0. E issued two simultaneous refreshes through different transports.
One succeeded and one detected reuse. SQL showed 2/2/4/2/1/1 and the winning
child was unusable. Logout invalidated the second family, with offline wallet
access still allowed. A new login yielded 2/3/5/2/1/2. Refresh after restart
and logout-all preceded H. Of 32 mixed attempts four registered, 20 unknown
logins were rejected and eight were throttled. The health probe succeeded.
The final auth snapshot was 6/3/6/3/0/3. No unexpected auth failures occurred.

TestSharedHashAdmission occupied both hashing permits and observed both transports waiting and canceling without consuming an additional permit. Focused tests cover forged and invalid JWT claims, error details, unknown
commit priority, correlation, payload redaction, controlled panic followed
by a successful RPC, and startup port collision. Real clients checked protected
history, ownership, invalid replay, duplicate metadata, disabled reflection
and oversized messages. Both services reported unavailable during PostgreSQL
loss while HTTP liveness stayed up. Reconnection restored readiness. A locked
wallet read completed after SIGTERM during drain. A separate process holding
a health Watch reached the 500ms test drain ceiling and forced shutdown.
These tests cover bounded concurrency. Sustained capacity remains unmeasured.

### Chunk 09 pre-commit verification

The three Make targets ran TestNetwork in 23.87s, 24.03s and 24.23s.
After smoke-grpc rebuilt the child services, both build records showed
`-race=true`. The explicit tagged run passed in 23.26s (24.594s for the
package). To repeat after building with smoke-grpc, run from the project root.

```sh
go version -m bin/auth
go version -m bin/wallet
go test -race -count=1 -tags=grpcintegration -timeout=300s -v ./internal/grpctest
```

All four runs reproduced the accounting totals above without race reports.
SIGTERM drained the in-flight wallet read, stopped auth and exercised the
bounded forced stop on a second wallet with an open Watch. The restarted
wallet and auth processes each received SIGINT, exited successfully and
logged their normal shutdown without a forced stop. Both development
databases remained empty and their migration versions stayed clean.
