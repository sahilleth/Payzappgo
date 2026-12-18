# Local security boundary

Use synthetic data only. The wallet and PostgreSQL default to loopback. HTTP is
plaintext with public probes. DB_SSLMODE=disable is accepted only for loopback
development and tests. Other deployments require verify-full and a trusted CA.
Keep .env private (0600). Never share rendered Compose configuration or container
environment output. Docker administrators can inspect the password. Do not log
configuration, connection strings or raw driver errors.

Compose initializes a privileged bootstrap role. This is a local sandbox limitation.
Use separate restricted runtime roles, managed secrets, transport security and
authenticated endpoints before any nonlocal use. No real payment processing is available.

## Ledger controls

Migration commands accept local development or test settings and pass credentials
in memory. Rollback requires database-specific confirmation. The test harness
needs CREATEDB and must run only against a dedicated local sandbox. Never grant
this capability to an application role. Posting triggers protect ordinary SQL
writes. Schema owners and superusers can disable triggers or drop objects.
Restrict DDL, schema creation and administrative operations before shared use.
Only a verified subject authorizes normal wallet operations.

## Store boundary

SQL parameters carry data separately from SQL text. Treat journal references
and descriptions as sensitive. Never serialize raw PostgreSQL diagnostics,
unwrapped errors or connection configuration. Only expose reviewed domain codes
in future APIs. An uncertain commit must be reconciled before another attempt.
The generator container receives only SQL sources and sqlc configuration.

## HTTP and logs

Require static messages, reviewed attributes and registered route patterns.
Exclude query strings, untrusted paths, request bodies, authorization, cookies,
forwarding headers, driver errors and panic payloads. Correlation IDs are
untrusted and may repeat. Never put credentials into them. They convey no
authorization or financial replay protection.

Responses use no-store, nosniff, no-referrer and frame denial. Only the [gateway](GATEWAY.md) offers exact-origin CORS opt-in. It ignores forwarded addresses. [Redis admission](RATE_LIMITING.md) fails closed. Future trusted TLS
ingress configuration must enforce HTTPS and
production HSTS after HTTPS rollout. Internal mTLS remains planned.

## Development identity
Only explicit test-header fixtures allow local owner impersonation. Never proxy,
tunnel or publish the sandbox. Both hosts must be literal loopback addresses
and the environment must be development or test. Use disposable synthetic
data. Keep owner IDs, references and financial payloads out of logs. Treat
ambiguous writes as unresolved and investigate before further action.

## Transfer access
DEV_WALLET_API permits spending pre-existing sandbox balances even with
SANDBOX_FUNDING off. Only a matching source owner may debit. A destination
can belong to another owner. Successful sending implies a valid recipient
wallet and currency. Do not expose this service outside an isolated
local sandbox. Avoid recording references in URLs in external access logs.

## Replay security
Do not log keys, cache bytes, fingerprints or submitted headers. Retained
receipts contain owner or wallet identifiers and financial metadata. Restrict
database, backup, Redis and Docker access. Bind Redis only to loopback and
choose a private REDIS_PASSWORD for local isolation. Redis contents are
untrusted. Every hit requires a matching scoped PostgreSQL result and digest.
Keys provide no authentication. JWT verification precedes replay.

## Session threats

See [password and session controls](AUTHENTICATION.md) and [JWT trust boundaries](AUTHORIZATION.md). Registration conflicts reveal email membership. A stolen refresh token can win a race before reuse is detected. Serialize rotation and sign in after response loss. Keep tokens out of URLs, CLI traces, shared shells, logs and source control. Never publish plaintext listeners.

## RPC threats

See [gRPC security and operations](GRPC.md). Both listeners are disabled by default. Use explicit plaintext only for isolated synthetic loopback tests. Local processes capable of intercepting traffic or replacing listeners can steal credentials. Never accept destinations from clients. Restrict the gateway to trusted service addresses. Do not print token-bearing grpcurl responses in shared terminals. HTTP fixture identities are prohibited in wallet RPC mode. Only health streams are exposed. No financial streaming, reflection, TLS fallback or production mode is provided.
