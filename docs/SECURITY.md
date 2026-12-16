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
