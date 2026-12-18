# Wallet HTTP API

By default only GET and HEAD on the two probe paths are supported. HEAD returns no body.

| Request | HTTP | JSON | Meaning |
|---|---|---|---|
| GET /healthz | 200 | `{"status":"ok"}` | Process responds independently of PostgreSQL |
| GET /readyz | 200 | `{"status":"ready"}` | Bounded PostgreSQL ping succeeded |
| GET /readyz | 503 | `{"status":"unavailable"}` | Database unavailable or service draining |

Readiness checks connectivity only. Probes retain their original response bodies.
Application responses include X-Request-ID and Cache-Control no-store. Use a
single ASCII ID of 1–64 letters, digits, hyphens or underscores, or omit it.

## Error envelope

```json
{"error":{"code":"NOT_FOUND","message":"Resource not found.","request_id":"probe-04"}}
```

Messages are fixed. Validation may include an optional fields object with
approved field names and generic explanations. Never parse messages for control
flow. No SQL, stack, submitted value or internal cause is returned.

| HTTP | Code | Source or ledger cause |
|---|---|---|
| 400 | INVALID_REQUEST | Malformed or missing JSON, unknown fields, trailing data |
| 401 | AUTH_REQUIRED, INVALID_TOKEN, TOKEN_EXPIRED | Missing, invalid or expired bearer |
| 403 | FORBIDDEN | Forbidden owner header or disabled funding |
| 404 | NOT_FOUND | Unknown path, ErrAccount, ErrJournal |
| 405 | METHOD_NOT_ALLOWED | Wrong method on a probe. Allow contains GET, HEAD |
| 409 | CONFLICT | ErrWallet, ErrReference, ErrState, ErrImmutable, ErrReversal, ErrConflict |
| 413 | REQUEST_TOO_LARGE | Body limit |
| 415 | UNSUPPORTED_MEDIA_TYPE | Unsupported JSON media type |
| 422 | VALIDATION_FAILED | ErrAmount, ErrCurrency, ErrMismatch, ErrUnbalanced, ErrInvalid |
| 422 | INSUFFICIENT_FUNDS | ErrFunds |
| 429 | RATE_LIMITED | Shared per-process login budget |
| 500 | INTERNAL_ERROR | ErrStorage, unknown errors or panic before commitment |
| 500 | COMMIT_UNKNOWN | ErrCommit. Reconcile before taking any further action |
| 503 | SERVICE_UNAVAILABLE | ErrUnavailable |
| 504 | REQUEST_TIMEOUT | Execution deadline exceeded before commitment |

The adapter preserves wrapped causes. A conflict indicates existing state,
validation identifies invalid inputs and insufficient funds has a separate
business code. Commit uncertainty takes priority over wrapped causes. It has
no Retry-After header. Never assume a financial operation failed because of
a timeout, disconnect or ambiguous commit. Financial routes require explicit local enablement.

## Development wallet v1

See [OpenAPI 3.0.3](../api/wallet.v1.json) for machine-readable schemas and
examples and [WALLET.md](WALLET.md) for local execution and reconciliation.
The default is probes only. Enable DEV_WALLET_API on loopback in development
or test. Funding separately requires SANDBOX_FUNDING. Send a Bearer access token on each business operation. Owner and path IDs are nonzero hyphenated UUIDs.

| Method and path | Input | Success |
|---|---|---|
| POST /v1/transfers | Transfer JSON | 201 Transfer receipt |
| POST /v1/wallets | Create JSON | 201 Wallet with Location |
| GET /v1/wallets | No parameters | 200 object with wallets array, up to two Wallets |
| GET /v1/wallets/{id} | Wallet UUID | 200 Wallet |
| GET /v1/wallets/{id}/balance | Wallet UUID | 200 Balance |
| POST /v1/wallets/{id}/deposits | Wallet UUID and Deposit JSON | 201 Transaction |
| GET /v1/wallets/{id}/transactions | Wallet UUID, optional limit and cursor or reference alone | 200 History |

POST requires application/json. Unknown fields, duplicate keys including
case or escape variants, trailing documents and malformed JSON return 400.
No query keys are accepted outside history. History rejects repeated, empty,
unknown and incompatible parameters with 422. GET needs no body.

- Create has name (1–80 Unicode characters, no control characters or surrounding
  whitespace) and currency (INR or USD). Owner comes only from the header.
- Wallet has id, owner_id, name, currency and created_at (RFC 3339).
- Balance has wallet_id, currency and balance (posted integer minor units).
- Deposit has amount (integer minor units 1–100000000), currency matching
  the wallet and reference (1–64 ASCII letters, digits, underscores or hyphens).
- Transaction has wallet_id, transaction_id, reference, type (deposit, transfer, reversal
  or entry), direction (debit or credit), amount, currency, posted_at (RFC 3339),
  state (posted) and optional reversal_of UUID.
- History has transactions (array of wallet lines) and optional next_cursor.
  Default limit 20, range 1–100. Omitted cursor starts at the newest posting.
  A reference filter returns matching posted lines or an empty array.

All error responses use the envelope above. Missing, malformed or duplicated
identity and disabled funding return 403. A disabled API, missing wallet,
foreign wallet or system ID returns 404. Wrong methods return 405. Duplicate
wallets and globally duplicate references return 409. Oversized bodies return
413 and invalid media types 415. Invalid nonzero UUID requirements, names,
currencies, business amounts and cursors return 422. A JSON type mismatch
or integer decoding overflow returns 400. Storage errors return 500, database
unavailability 503 and uncommitted read deadlines 504. An uncertain commit or
expired mutation before response commitment returns 500 COMMIT_UNKNOWN.

See [the wallet walkthrough](WALLET.md) for local startup and recovery steps.

## POST /v1/transfers
Requires the same Bearer credential and strict JSON as wallet creation. Send distinct
nonzero source_wallet_id and destination_wallet_id UUIDs, amount (1 through
MAX_TRANSFER_MINOR, default and cap 100000000), currency (INR or USD matching
both wallets) and reference using the global deposit format. Success returns
201 with the five fields plus transfer_id UUID and status posted. See
[examples](TRANSFERS.md) and [OpenAPI](../api/wallet.v1.json).

Missing identity returns 403. Foreign source, system accounts or missing
wallets return 404. Duplicate references and exhausted retries return 409.
Insufficient balance returns 422 INSUFFICIENT_FUNDS. Self-transfer, overflow
of the recipient balance and currency mismatch return 422 VALIDATION_FAILED.
The common transport errors above apply. Investigate 500 COMMIT_UNKNOWN
through GET /v1/wallets/{id}/transactions?reference=REF using either owned
wallet. Expect type transfer and transaction_id equal to transfer_id.
No counterparty identity is included. Never automatically retry.

## Required mutation headers
Send exactly one Idempotency-Key matching `^[A-Za-z0-9_-]{1,128}$` on
creation, deposit and transfer. Invalid keys return 400 INVALID_REQUEST.
A completed key with changed valid inputs returns 409 IDEMPOTENCY_KEY_REUSED.
A fresh key reusing a business reference still returns 409 CONFLICT.
Matching retries wait for the transaction, then replay the original 201
and JSON with Idempotency-Replayed: true. Each attempt gets its own transport
headers. After COMMIT_UNKNOWN investigate before retrying with the original
key and body. See [failure semantics](IDEMPOTENCY.md).

## Auth service

See [auth OpenAPI](../api/auth.v1.json). Under /v1/auth, POST register returns 201 with id, email and created_at. POST login accepts the same email and password JSON and returns 200 with access_token, token_type, expires_in and refresh_token. POST refresh takes only refresh_token and replaces both credentials. Use one Bearer access credential for GET me and empty POST logout or logout-all (204). Probes stay public. Never retry uncertain refreshes. See [session recovery](AUTHENTICATION.md).

401 covers AUTH_REQUIRED, INVALID_CREDENTIALS, INVALID_TOKEN, TOKEN_EXPIRED, INVALID_REFRESH_TOKEN, REFRESH_TOKEN_REUSED and SESSION_REVOKED. Disabled login is generic. ACCOUNT_DISABLED and FORBIDDEN return 403, EMAIL_ALREADY_REGISTERED returns 409 and RATE_LIMITED returns 429.

## gRPC v1

[RPC inventory, metadata, error mapping and examples](GRPC.md) accompany the two HTTP OpenAPI specifications. AuthService and WalletService use [versioned contracts](PROTOBUF.md). REST and RPC share operation identifiers. Always reuse the original idempotency key and business input for recovery.

## Gateway REST

The [gateway specification](../api/gateway.v1.json) combines the [13 RPC mappings](GATEWAY.md#routes) with local HTTP probes. Use one Bearer header for protected calls and one Idempotency-Key for wallet mutations. Gateway quota rejection adds Retry-After when available. Redis admission failure returns 503. The direct auth registration and refresh contracts now include 429.
