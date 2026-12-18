# Ledger persistence

## Generation

Run `make sqlc-generate` followed by `make sqlc-check` from the repository
root. Docker runs sqlc 1.31.1 pinned by digest in scripts/sqlc.sh. Only a
temporary copy of db and sqlc.yaml is mounted. The container runs with the
caller's UID and networking disabled. Docker may download the image first.
Generation reads the actual PostgreSQL up migrations. There is no shadow schema.
The check regenerates into a fresh directory and compares the whole output tree,
including untracked, missing and surplus files, without changing the working copy.
Keep all generated Go files with the SQL change. Never edit them manually.
If a query file is retired, review and remove the obsolete generated file.

| Query source | Generated operations |
|---|---|
| db/queries/accounts.sql | CreateWallet, CreateSystem, Account, Wallet, Wallets, Balance |
| db/queries/journals.sql | Draft, Journal, ByReference, State, LockJournal, Post, Void, Reversal |
| db/queries/entries.sql | AddLine, Lines, Entries, History, CopyInverse |

sqlc.yaml emits pgx/v5 DBTX, Queries, WithTx, Querier, parameter structs and
models in internal/ledger/ledgerdb. Each query uses bound parameters. Nullable
owner and reversal UUIDs are *uuid.UUID and nullable posting times are *time.Time.
Other UUIDs and timestamps use uuid.UUID and time.Time. Generated normal balance
is nullable in sqlc metadata so the mapper rejects an unexpected null. Currency
uses text in the generated layer and a validated Currency in the domain. The
entry direction enum is shared. Database revisions stay internal.

## Store contract

Construct ledger.New(pool, retries) with a caller-owned pgxpool. Supply contexts
with deadlines. Wallet business routes require explicit local enablement.

- CreateWallet fixes the classification to liability. CreateSystem validates Kind.
  Account, Wallet, Wallets and Balance support ID, owner and currency lookups.
  Wallets has at most two rows per owner under the current currency constraints.
- CreateDraft, AddEntry, Post and Void manage persistent drafts. Each operation
  is independent. An unsuccessful Post leaves an existing draft intact.
- Execute accepts a Header and Lines. Each line inherits journal currency and
  is checked against the account. Draft creation, all inserts, posting and
  readback share a transaction. Reverse copies all opposite directions from
  an immutable posted source, then posts with the same atomicity.
- Journal and ByReference return all entries ordered by ID. Draft reads lock
  the header to avoid split snapshots. State returns only the lifecycle state.
- Entries pages all account lines including drafts by descending identity.
  Pass zero for the initial cursor, then the last ID for an exclusive upper bound.
  History returns recent posted lines by posting time and entry ID descending.
  Both accept limits of 1 through 100. Complete journals are intentionally
  bounded to 100 lines with one overflow detection row.

## Money

Amount is signed int64 in minor units. Entries require positive amounts.
Storage uses minor_amount and the view returns exact numeric sums. pgtype.Numeric
carries a big integer coefficient and decimal exponent. Conversion checks
validity and finiteness, rejects missing coefficients, bounds exponents,
multiplies or divides by powers of ten and requires zero remainder and IsInt64.
Signed system balances retain their sign. Null is an error, never zero.
The database bounds balances symmetrically at ±9223372036854775807.
The Go converter also accepts MinInt64 for exact signed input. No float path exists.

## Transactions and errors

Each explicit attempt begins on the pool and passes only db.New(tx) to the
callback. Rollback runs on errors and panics with an independent three-second
cleanup context. Success is returned only after commit. The callback must
contain no external effects. PostgreSQL serialization failure (40001) and
deadlock (40P01) retry the whole transaction. The constructor clamps additional
attempts to 0–8. Full jitter draws from zero up to an exponentially increasing
window starting at 5 ms and capped at 250 ms. Cancellation stops waiting.
Wallet creation uses explicit commit handling. Standalone draft creation uses autocommit.

Use errors.Is with ledger.Code values. Error text is safe for internal reporting.
The wrapped driver cause is for controlled diagnostics only.

| Signal | Domain result |
|---|---|
| Missing account or journal row | ErrAccount or ErrJournal by operation |
| 23505 with wallet_owner_currency, transactions_reference_key, posted_reversal | ErrWallet, ErrReference, ErrReversal |
| 23514 with journal_balanced, wallet_nonnegative, balance_range, exact_reversal | ErrUnbalanced, ErrFunds, ErrAmount, ErrState |
| 23514 with currency_code_check or minor_amount_check | ErrCurrency or ErrAmount |
| Invalid input, account currency mismatch, closed journal | ErrInvalid, ErrMismatch, ErrState or ErrImmutable |
| 23001, 23503, 22003 | ErrImmutable, ErrMismatch after existence checks, ErrAmount |
| 40001 or 40P01 after retries | ErrConflict |
| Connection loss, server unavailable or capacity errors | ErrUnavailable |
| Unknown transport outcome at explicit commit | ErrCommit |
| Unexpected PostgreSQL error | ErrStorage |

Never replay an ambiguous write automatically. Reconcile by unique reference
and check the full journal before deciding what happened. A unique reference
does not provide request idempotency. See IDEMPOTENCY.md for scoped replay.

## Verification

Export the trusted local configuration per README, start Compose and run
`make test-integration`, `make test-ledger` and `make test-store`. The latter
uses the store build tag, uncached tests and Go's race detector. Both ledger
suites share the random database harness and exercise the migration cycle.
A separate repeatable-read pool and an account lock force a real 40001.
An independent session observes the lock and a pgx tracer counts conflicts.
The test verifies successful posting only once. See LIMITATIONS.md for gaps.

## Wallet queries
EnsureFunding inserts deterministic assets with conflict verification by the
store. JournalSize bounds line additions and reversal work. HistoryAnchor and
PostedPage select owned posted entries in descending posting time and ID order.
See WALLET.md for the cursor contract and reference filter.

## Transfer queries
LockWallet uses a primary-key lookup with FOR NO KEY UPDATE. Each transaction
calls it twice in ascending UUID order before ByReference and Balance.
Transaction-scoped execute reuses Draft, AddLine, Post and bounded Lines.
PostedPage classifies wallet-transfer lines alongside deposits and reversals.
The unique reference index remains authoritative. No migration is needed.
The disposable transfer suite exercises real 40P01 recovery and cancellation
while blocked. See TRANSFERS.md for the isolation assumptions.

## Migration 3
db/queries/idempotency.sql generates ClaimMutation, MutationResult and
SaveMutation. The bound ledger store uses its supplied queries and has no
pool. Once explicitly uses READ COMMITTED to observe a preceding lock holder
in a fresh statement. The entire callback is retried on confirmed conflicts.
Refer to [the durable result schema](IDEMPOTENCY.md).

## Auth persistence

sqlc.auth.yaml reads db/auth/migrations and db/auth/queries and writes internal/auth/authdb. Run make sqlc-auth-generate and make sqlc-auth-check. Auth uses an independent schema_migrations table. make test-auth performs up, repeat up, status, down and reapplication in disposable databases. Manual make auth-migrate-down requires CONFIRM_DOWN=drop-<database> and the down SQL locks users and refuses populated databases. Never run against development data. A refused migration can leave a dirty version requiring inspection.

## Transport compatibility

Generated Protobuf types stay outside the sqlc packages. The wallet RPC adapter shares the existing transaction-bound store and JSON receipt schema. Auth uses its own existing database. No Chunk 09 migration is needed. Use make sqlc-check and make sqlc-auth-check separately from make proto-check.
