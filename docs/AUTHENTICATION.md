# Authentication sandbox

The auth executable owns an independent pgx pool, signing key and PostgreSQL database. It uses the shared HTTP limits, request IDs, sanitized logs and signal drain. GET /healthz checks process liveness. GET /readyz checks Redis and access to all four auth tables. Neither requires credentials. Only use disposable identities on trusted loopback hosts. This service has no email verification, password recovery or production deployment mode.

Registration, login and refresh check [distributed limits](RATE_LIMITING.md) on HTTP and RPC before sensitive work. Redis outage returns 503. Duplicate emails remain distinguishable.

## Local setup

Prepare .env as described in README. Export its contents in each service shell. Run key generation once per fresh destination. Skip that command when the files already exist.

```sh
set -a
. ./.env
set +a
make infra-up
make migrate-up
make auth-db-init
make auth-migrate-up
make auth-migrate-status
make auth-keys
make run-auth
```

In another shell with the same database settings run `DEV_WALLET_API=true SANDBOX_FUNDING=true make run-wallet`. Stop each with Ctrl-C. Use this helper in a third private shell with tracing disabled, curl, uuidgen, openssl and jq. It creates a fresh synthetic user per call. For wallet and transfer examples keep the resulting S and R variables in that shell. Avoid printing credentials or recording commands containing expanded secrets.

```sh
local_session() {
  body=$(jq -nc --arg email "$(uuidgen)@example.test" --arg password "$(openssl rand -hex 24)" '{email:$email,password:$password}')
  base=http://127.0.0.1:8082/v1/auth
  printf '%s' "$body" | curl -fsS -H 'Content-Type: application/json' --data-binary @- "$base/register" >/dev/null || return 1
  printf '%s' "$body" | curl -fsS -H 'Content-Type: application/json' --data-binary @- "$base/login" | jq -er '.access_token | "Authorization: Bearer " + .'
}
S=$(local_session)
R=$(local_session)
printf '%s\n' "$S" | curl -fsS -H @- http://127.0.0.1:8082/v1/auth/me
```

AUTH_HOST and AUTH_PORT default to 127.0.0.1 and 8082. AUTH_DB_* overrides corresponding wallet DB settings except AUTH_DB_NAME which defaults independently to payzappgo_auth. The sandbox requires distinct names, literal loopback hosts and development or test mode. Local bootstrap privileges are shared. Separate roles are required before shared deployment in Chunk 21.

## Data and transactions

```mermaid
erDiagram
 users ||--o{ refresh_sessions : owns
 refresh_sessions ||--o{ refresh_tokens : contains
 refresh_tokens o|--o| refresh_tokens : replaces
 refresh_sessions ||--o{ security_events : records
```

Auth migration 1 gives each user a random UUID, unique normalized email, PHC hash, active/disabled status and creation/update times. A session UUID identifies one family with fixed expiry and optional revocation time and reason. Digest primary keys, a partial unique index on unconsumed tokens and a deferred same-family successor FK enforce lineage. Events record session, kind and time without secret values. No cross-database joins or registration ledger writes occur.

Registration trims email whitespace and lowercases the whole address, accepts a simple ASCII mailbox with dotted DNS domain, at most 254 bytes and 64 local bytes. Duplicate registration returns 409 and reveals membership. Passwords preserve whitespace and Unicode, require at least 12 code points, at most 256 UTF-8 bytes and some non-whitespace. Bodies are capped at 8192 bytes.

Argon2id v19 uses a fresh 16-byte salt, 65536 KiB, three passes, two lanes and 32-byte output. Only this exact PHC profile is accepted before deriving and comparing in constant time. See [RFC 9106](https://www.rfc-editor.org/rfc/rfc9106.html) for parameter tradeoffs. To upgrade, explicitly allow bounded historical profiles and rehash after successful verification with a new salt. Apple M3, Go 1.27.5, five iterations averaged 64,269,658 ns/op, 67,117,489 B/op and 58 allocations/op.

```sh
go test -run '^$' -bench BenchmarkArgon2id -benchmem -benchtime=5x ./internal/auth
make sqlc-auth-check
make test-auth
make test-auth-concurrency
make smoke-auth
```

AUTH_PASSWORD_HASH_CONCURRENCY defaults to two (1–8), about 128 MiB of simultaneous Argon2 working memory before runtime overhead. Waiting is cancellable. Active derivation finishes before releasing a slot. Unknown users incur dummy verification. A single process-wide counter admits 20 decoded login attempts per 30-second window, irrespective of forwarding headers. Clients can exhaust that budget for others. This does not equalize every timing path or bound total process memory.

## Rotation and recovery

Login verifies credentials and locks the active user before creating a session. A refresh secret contains 32 random bytes encoded as 43 unpadded base64url characters. Only SHA-256 of the decoded bytes is stored. AUTH_REFRESH_TOKEN_TTL and AUTH_SESSION_MAX_AGE default to 168h. Each successor expires at the earlier of its own deadline or the original session deadline.

Under READ COMMITTED resolve the digest, then lock user, owned session and token in that order. Check state under lock. Consume the original, link and insert its replacement, record rotation and sign before commit. Return credentials only after confirmation. Transactions respect request cancellation and an eight-second ceiling. A failed insertion rolls everything back. Reuse commits the family revocation and event before returning 401. Concurrent refreshes can invalidate even the winning replacement. Serialize refreshes and replace both credentials together. After response loss or COMMIT_UNKNOWN sign in again and use logout-all if an orphan session is suspected. Never replay the old secret. See [RFC 9700 section 4.14](https://www.rfc-editor.org/rfc/rfc9700.html#section-4.14).

Logout is safe to repeat for the current session. Logout-all requires a live caller session and revokes all its user's families. A concurrent login serialized after that revocation starts a new family. Profile checks user and family status online. See [wallet authorization](AUTHORIZATION.md) for offline behavior and key rotation.

## Verification evidence

The following counts come from disposable PostgreSQL tables. Active means an unconsumed, unexpired token in an unexpired, unrevoked family. Each row uses its own fixture except C, G and H which share one HTTP run. There were no unexpected failures.

| Scenario | Outcome | Users | Sessions | Tokens | Consumed | Active | Revoked families |
|---|---|---:|---:|---:|---:|---:|---:|
| A | 50 registrations, 1 created and 49 conflicts in each of three runs | 1 | 0 | 0 | 0 | 0 | 0 |
| B | 8 refreshes, 1 success, 1 reuse, 6 revoked | 1 | 1 | 2 | 1 | 0 | 1 |
| C | Two auth processes, 1 success and 1 reuse | 2 | 1 | 2 | 1 | 0 | 1 |
| D | Both succeeded when refresh won once | 1 | 1 | 2 | 1 | 0 | 1 |
| D | Logout won twice, 1 revoked response per run | 1 | 1 | 1 | 0 | 0 | 1 |
| E | Logout-all won, 1 revoked response in each run | 1 | 2 | 2 | 0 | 0 | 2 |
| F | Trigger rejected successor, original remained active | 1 | 1 | 1 | 0 | 1 | 0 |
| F | Successful rotation after trigger removal | 1 | 1 | 2 | 1 | 1 | 0 |
| G | After financial tests and subsequent logout and login checks, before restart | 2 | 6 | 9 | 3 | 1 | 5 |
| H | 28 unknown logins, 20 rejected and 8 throttled after restart | 2 | 6 | 10 | 4 | 1 | 5 |

The health probe succeeded during H. A separate cancellation test occupied two permits and canceled 12 waiters. An extra one-second access token expired before replay and returned TOKEN_EXPIRED. The final SQL snapshot contained two users, seven sessions, eleven token digests, four consumed tokens, two active tokens and five revoked sessions. See [financial results](AUTHORIZATION.md).

## Shared RPC session state

[AuthService](GRPC.md) calls the same Service as HTTP. The process shares hashing admission and the fixed login budget. Concurrent use of one refresh credential across transports consumed it once and revoked the winning successor's family. Serialize rotation across all clients. Reauthenticate after an ambiguous response.
