# Local security boundary

Use synthetic data only. The wallet and PostgreSQL default to loopback. HTTP is
plaintext and unauthenticated. DB_SSLMODE=disable is accepted only for loopback
development and tests. Other deployments require verify-full and a trusted CA.
Keep .env private (0600). Never share rendered Compose configuration or container
environment output. Docker administrators can inspect the password. Do not log
configuration, connection strings or raw driver errors.

Compose initializes a privileged bootstrap role. This is a local sandbox limitation.
Use separate restricted runtime roles, managed secrets, transport security and
authenticated endpoints before any nonlocal use. No payment APIs exist.

## Ledger controls

Migration commands accept local development or test settings and pass credentials
in memory. Rollback requires database-specific confirmation. The test harness
needs CREATEDB and must run only against a dedicated local sandbox. Never grant
this capability to an application role. Posting triggers protect ordinary SQL
writes. Schema owners and superusers can disable triggers or drop objects.
Restrict DDL, schema creation and administrative operations before shared use.
Owner UUIDs identify wallets but provide no authentication or authorization.

## Store boundary

SQL parameters carry data separately from SQL text. Treat journal references
and descriptions as sensitive. Never serialize raw PostgreSQL diagnostics,
unwrapped errors or connection configuration. Only expose reviewed domain codes
in future APIs. An uncertain commit must be reconciled before another attempt.
The generator container receives only SQL sources and sqlc configuration.
