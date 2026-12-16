# Wallet HTTP API

Only GET and HEAD on the two probe paths are supported. HEAD returns no body.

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
| 401 | UNAUTHORIZED | Reserved category |
| 403 | FORBIDDEN | Reserved category |
| 404 | NOT_FOUND | Unknown path, ErrAccount, ErrJournal |
| 405 | METHOD_NOT_ALLOWED | Wrong method on a probe. Allow contains GET, HEAD |
| 409 | CONFLICT | ErrWallet, ErrReference, ErrState, ErrImmutable, ErrReversal, ErrConflict |
| 413 | REQUEST_TOO_LARGE | Body limit |
| 415 | UNSUPPORTED_MEDIA_TYPE | Unsupported JSON media type |
| 422 | VALIDATION_FAILED | ErrAmount, ErrCurrency, ErrMismatch, ErrUnbalanced, ErrInvalid |
| 422 | INSUFFICIENT_FUNDS | ErrFunds |
| 429 | RATE_LIMITED | Reserved category |
| 500 | INTERNAL_ERROR | ErrStorage, unknown errors or panic before commitment |
| 500 | COMMIT_UNKNOWN | ErrCommit. Reconcile before taking any further action |
| 503 | SERVICE_UNAVAILABLE | ErrUnavailable |
| 504 | REQUEST_TIMEOUT | Execution deadline exceeded before commitment |

The adapter preserves wrapped causes. A conflict indicates existing state,
validation identifies invalid inputs and insufficient funds has a separate
business code. Commit uncertainty takes priority over wrapped causes. It has
no Retry-After header. Never assume a financial operation failed because of
a timeout, disconnect or ambiguous commit. No financial route is exposed.
