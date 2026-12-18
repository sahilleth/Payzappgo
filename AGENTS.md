# PayzappGo engineering rules

Work only in this repository, module github.com/sahilleth/Payzappgo.
Never change origin (https://github.com/sahilleth/Payzappgo.git), commit or push without
explicit approval. Never stage secrets or private keys. Inspect ../payments-reference
(https://www.fiston.dev/code/payments.git) read-only using Git objects. Never switch its
branches, run generators there or edit it. Preserve licenses and attribution.

## Execution
- Implement one authorized chunk at a time. First read this file and docs/PROGRESS.md,
  inspect current code and corresponding reference branch, identify dependencies,
  compatibility, scope and acceptance criteria. Review source, tests, configuration,
  docs and infrastructure across episodes. Follow the user's roadmap for enhancements.
- Use real runtime implementations. Keep doubles in tests. Validate inputs, use least
  privilege and safe defaults, redact credentials and sensitive errors, bound operations
  and handle cancellation and graceful shutdown.
- Money uses integer minor units only. Require balanced double-entry postings, atomic
  financial transactions, ledger invariants, concurrency safety, double-spend prevention
  and idempotency. Use a transactional outbox, reliable consumers, bounded retries and
  explicit distributed failure handling.
- Format, vet, build, run meaningful unit, integration and race tests, fix failures and
  rerun affected checks. Test financial invariants and concurrent failures as applicable.
  Maintain README and docs/{ARCHITECTURE,PROGRESS,DECISIONS,API,REFERENCE_PARITY,SECURITY,DEPLOYMENT}.md.
  Report actual commands, outcomes, blockers, limitations, parity and suggested commit.
  Never silently skip requirements or invent results. Stop before the next chunk.

## Engineering completion reports

Preserve the requested report structure and use these four separate headings
for remaining limitations in every chunk. Write "None" under empty headings.

### Current Chunk Blockers
List incomplete mandatory deliverables and failed or unverified mandatory
checks that prevent approval. Identify the affected criterion, evidence and
action needed to resolve each blocker. Keep the chunk incomplete while any remain.

### Deferred Roadmap Features
List intentionally scheduled future functionality with its chunk number for
each feature. Use docs/PROGRESS.md and the latest user instructions. Identify
provisional assignments explicitly.

### Deferred Verification
For each advanced test outside current acceptance criteria, give the target
chunk number, what remains unverified and why waiting is acceptable given
current evidence and risk. Never defer a mandatory current check here.

### Known Technical Debt
Describe each existing weakness or architectural compromise, its impact and
the remediation needed. Include the target chunk when known. If a weakness
breaks a current acceptance criterion, report it as a blocker.

## Persistence
Keep docs/PERSISTENCE.md, docs/LEDGER.md and docs/LIMITATIONS.md current.
Track each limitation's origin, target, severity, status and evidence.
Leave applied migrations unchanged. Add versioned pairs, regenerate with
make sqlc-generate and run make sqlc-check. Never edit generated Go by hand.
Run make test-ledger and make test-store on disposable databases for ledger
changes. Use transaction-scoped queries only inside retry callbacks. Keep
external effects out of retries and never replay an uncertain commit.

## Shared platform
Maintain docs/PLATFORM.md and docs/API.md with configuration and contract changes.
Keep route patterns static, propagate request contexts and use fixed log messages.
Never log raw URLs, bodies, headers, credentials, driver causes or panic values.
Use the shared error catalog and test unknown commit outcomes separately.
Run the platform race suite. Simulate outages only on isolated infrastructure.

## Wallet sandbox
Keep DEV_WALLET_API and SANDBOX_FUNDING off by default. Require literal loopback
hosts and development or test mode. Never trust X-Dev-Owner-ID as authentication.
Keep posted queries owner-scoped and writes inside ledger transactions. Never
replay ambiguous commits. Run make test-wallet and make smoke-wallet on changes
to this boundary. Keep examples and api/wallet.v1.json synchronized.

## Transfers
Maintain docs/TRANSFERS.md and the wallet OpenAPI specification. Lock customer
accounts in immutable UUID order before reading posted balances. Keep transfer
validation, journal posting and commit inside one database transaction. Run
make test-transfer, make test-transfer-concurrency and make smoke-transfer.
Keep deliberate lock cycles inside disposable test databases.

## Durable replay
Require one validated Idempotency-Key on every wallet POST. Keep the full
owner and operation scope, immutable v1 fingerprint format and global financial
references. Claim before account locks, use the bound ledger store and persist
the receipt before commit. Never publish uncommitted data or trust Redis alone.
Keep migration 3 receipts indefinitely. Update docs/IDEMPOTENCY.md and OpenAPI.
Run make test-idempotency, test-idempotency-concurrency, test-redis and
smoke-idempotency. Use disposable infrastructure for faults and eviction.

## Authentication boundary

Keep credentials, token digests and session events in the independent auth database. Run make sqlc-auth-check, make test-auth, make test-auth-concurrency and make smoke-auth for identity changes. Never log tokens or commit keys. Require verified subjects before wallet lookup and replay. Reserve test-header for isolated test fixtures. Keep the user → session → token lock order and commit reuse revocations before responding.

## RPC contracts

Keep api/proto versioned. Never edit generated stubs or replace the v1 compatibility baseline during normal generation. Run make proto-generate, proto-check, proto-lint and proto-breaking. Keep all new application methods protected by default. Require explicit loopback plaintext opt-in in development or test. Reuse the authenticated subject, typed mutation inputs and JSON receipts across transports. Never replay refresh requests automatically. Run make test-grpc, test-grpc-integration, test-grpc-concurrency and smoke-grpc. Keep docs/GRPC.md and docs/PROTOBUF.md current.

## Gateway boundary

Keep the gateway loopback only and free of SQL, signing keys and financial logic. Use fixed generated RPC clients and explicitly classified routes. Preserve downstream verification and auth-service admission across transports. Redis failure must close admission. Run make test-gateway, test-rate-limit, test-gateway-integration, test-gateway-concurrency and smoke-gateway. Validate all three API specs. Only disposable fixtures may interrupt dependencies or clear counters.
