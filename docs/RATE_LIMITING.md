# Distributed admission in the loopback sandbox

Redis is required for gateway business routes and auth registration, login and refresh. Wallet's Redis receipt cache remains optional. Use the same Redis database and policy values on all replicas. There is no disable switch for admission.

## Policies

Each row specifies the default burst per one-minute window. Set RATE_LIMIT_NAME_CAPACITY (1 through 100000) and RATE_LIMIT_NAME_WINDOW (1s through 1h) with NAME replaced by the uppercase row name. Windows have millisecond precision.

| Name | Burst | Owner and scope |
|---|---:|---|
| GLOBAL | 1200 | Gateway across all classified application calls with allowed method and origin |
| PEER | 600 | Gateway per TCP peer IP, including missing and invalid JWTs |
| PUBLIC | 100 | Gateway per IP for registration, login and refresh combined |
| READ | 120 | Gateway per verified subject for protected GET |
| MUTATION | 60 | Gateway per verified subject for protected POST including logout and receipt replay |
| REGISTER | 60 | Auth service across all local callers before hashing |
| ATTEMPT | 180 | Auth service across all local login requests before the existing local guard |
| LOGIN | 20 | Auth service per normalized email before credential lookup and password verification |
| REFRESH | 120 | Auth service across local refresh attempts before session work |

Auth treats the entire allowed loopback network as one pool. This deliberately covers direct HTTP and gRPC and any number of gateway processes without accepting client-asserted peer addresses. The gateway separately measures the actual socket peer, unwraps mapped IPv4 and removes IPv6 zone and port. Forwarded and X-Forwarded-For never influence quotas. No trusted proxies are configured. NAT and shared hosts share limits. Direct wallet access remains internal and bypasses gateway traffic limits. Restrict backend reachability before deploying beyond this machine.

The existing per-process ceiling of 20 logins per 30 seconds and Argon2 admission still apply. Rotating access credentials keeps the same user quota. A login counts regardless of whether the name exists. This can temporarily deny a targeted account. Registration still discloses enrollment via 201 versus 409. Preserving the existing profile response supports existing clients, but hiding only the error message would still disclose membership. A future verified enrollment flow should acknowledge submissions uniformly and deliver results through a verified private channel.

## Atomicity and failure

Each admission uses one Lua EVAL against payzappgo:limit:v1:NAME:DIGEST with lowercase policy names and a SHA-256 hex digest of the scope. No body, token, email or IP is stored verbatim. Low-entropy inputs remain guessable to anyone with Redis access. The first admission sets 1 with PX. INCR retains that expiration. Full windows return the remaining Redis PTTL without extending the key. Redis controls expiration, so application clock skew does not affect decisions. Compared with continuous refill this provides an exact burst bound per anchored window, but adjacent windows can admit nearly twice the quota across their boundary.

Checks run outside database transactions. Each counter is atomic. Earlier checks remain charged if a later check, validation or business operation fails. No key is made per URL, request ID or idempotency key. GLOBAL bounds new peer and user scopes and ATTEMPT bounds new login identities per window. Every scope expires within an hour. Configure consistent windows and capacities and allow old windows to drain on changes. Redis restart without persistence, eviction or failover can reset budgets early. There is no strict quota guarantee across lost Redis state. Use isolated capacity and monitor memory before shared use.

A full window returns 429 RATE_LIMITED. Gateway windows advertise Retry-After in whole seconds rounded up. Backend throttles provide no remaining-time metadata, so this header is omitted. Redis failures return 503 SERVICE_UNAVAILABLE, including for gateway reads. No fallback counters or implicit retries. Redis uses the shared bounded eight-connection client with context propagation and a per-check deadline equal to dial + read + write timeouts (default 300ms). A timeout can consume an allowance without admitting a request. Successful financial execution and replay remain under PostgreSQL control. See [gateway evidence](GATEWAY.md).
