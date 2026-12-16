# Wallet probes

| Request | HTTP | JSON | Meaning |
|---|---|---|---|
| GET /healthz | 200 | `{"status":"ok"}` | HTTP process responds independently of PostgreSQL |
| GET /readyz | 200 | `{"status":"ready"}` | PostgreSQL ping succeeded |
| GET /readyz | 503 | `{"status":"unavailable"}` | Ping failed or exceeded DB_TIMEOUT |

Both probes are unauthenticated and return application/json with Cache-Control
no-store. GET routes also accept HEAD. Other methods receive 405. Unknown routes
receive 404. The standard mux uses plain text for routing errors. Readiness checks
connectivity only. No schema checks are performed.
