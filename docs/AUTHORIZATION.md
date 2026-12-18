# Wallet authorization

With DEV_WALLET_API enabled the default WALLET_AUTH_MODE is jwt. The wallet loads only the public Ed25519 verification key. The shared authn middleware requires one Authorization header with exact Bearer scheme and a single space. It checks signature, EdDSA allowlist, JWT type, local kid, issuer, sole audience, expiration, issue time, matching nbf, access token_use and canonical nonzero UUID sub, sid and jti. It caps tokens at 2048 bytes and refuses extra JOSE headers. See [RFC 8725](https://www.rfc-editor.org/rfc/rfc8725.html) for algorithm and audience validation.

The verified subject and session enter context before business handlers. Only the subject scopes wallet creation, listings, balances, deposits, source debits, history, reference lookup and replay. Foreign and system wallets appear missing. Another customer's wallet can receive a same-currency credit. Redis and PostgreSQL receipts never establish identity. Fingerprints exclude JWT, sid and jti so refreshed credentials and other sessions of the same user recover their original receipts. Registration never adopts historical development owner UUIDs.

Missing, expired and invalid credentials return 401. Supplying X-Dev-Owner-ID with a valid JWT returns 403. Only isolated APP_ENV=test with explicit WALLET_AUTH_MODE=test-header accepts the legacy selector and rejects bearer credentials. Never connect this impersonation-capable fixture to shared data. No failed JWT switches modes. Business listeners require local development or test and literal loopback. Deposits also require SANDBOX_FUNDING.

## Residual access and keys

Wallet verification is offline. Theft of a valid bearer grants its authority until expiry plus clock tolerance, even after account disablement, logout, reuse detection or session expiry. The auth profile checks live status. AUTH_ACCESS_TOKEN_TTL defaults to 15m with a whole-second maximum of 1h. AUTH_CLOCK_SKEW defaults to 5s, maximum 30s. Both services must agree on AUTH_JWT_ISSUER, AUTH_JWT_AUDIENCE, AUTH_JWT_KEY_ID and public key. No remote key discovery occurs.

For manual rotation stop both services. Choose fresh AUTH_JWT_PRIVATE_KEY_FILE and AUTH_JWT_PUBLIC_KEY_FILE destinations under an ignored private directory and a new key ID. Run make auth-keys once. Keep the PKCS8 private file with auth only, mode 0600. Distribute the corresponding trusted public file to wallet. Restart both with the new ID. Only one key is accepted, so old access tokens stop working and clients need refresh or login. Protect the public file against replacement. Signing key compromise requires immediate rotation and investigation of sessions. Production secret management belongs to Chunk 21.

## Evidence

The disposable smoke test runs two auth binaries and one wallet, verifies owner isolation, cross-session replay, family reuse, offline access after logout and restart recovery. The duplicate burst produced one original and 99 replays. Of 100 distinct debits, 50 succeeded and 50 lacked funds. Independent SQL found 53 posted journals, 106 entries, 55 receipts and 222000 minor units on each side. The funded 111000 INR minor units ended entirely with the recipient. Redis shutdown preserved replay. Logs were checked for synthetic passwords, credentials, tokens and private material. These bounded checks establish no production capacity or compliance guarantee.

## RPC principal

Each protected unary RPC requires one authorization metadata value. The shared verifier adds the same typed subject and session to context. The server rejects owner selector metadata. Invalid credentials cannot enter the wallet receipt path. A test-header wallet cannot enable RPC. See [authorization order](GRPC.md).

## Gateway authorization

The [gateway](GATEWAY.md) rejects spoofed identities, requires a verified JWT for every protected operation and scopes read and write quotas by subject. Backend RPCs reverify the credential before ownership checks or replay. Forwarding headers never authenticate a user. No development owner selector is available.
