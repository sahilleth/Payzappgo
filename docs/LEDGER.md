# Wallet ledger

This is a PostgreSQL 17 sandbox. All examples use synthetic accounts. The HTTP
service defaults to probes only. No external settlement takes place.

## Accounts and units

Double entry records the two sides of each movement. In a single currency the
debit total must equal the credit total. Normal balance means which side
increases an account. The database generates that side from the account kind.

| Kind | Debit | Credit | Example |
|---|---|---|---|
| Asset | Increase | Decrease | Sandbox cash |
| Expense | Increase | Decrease | Processing cost |
| Liability | Decrease | Increase | Customer wallet |
| Equity | Decrease | Increase | Capital |
| Revenue | Decrease | Increase | Fees |

A wallet is an owner-linked liability account. Its UUID identifies the wallet.
The owner UUID is an external identity with no local user table. Each owner
can have one wallet per currency. An increase in a customer's spendable funds
increases what the platform owes that customer. The asset backing those funds
belongs in a separate system account with a null owner.

INR and USD each have two decimal places. INR 100.25 is 10025 paise and USD
12.34 is 1234 cents. Pass integer minor units directly. Never convert via floats
or precast fractions to integers. The minor_amount domain uses unconstrained
numeric with an integrality check because an integer column or numeric with
scale zero can round before checking. Values must be positive and at most
9223372036854775807. Exact numeric sums avoid intermediate bigint overflow.
Posting rejects absolute balances above that limit and negative wallet balances.
No currency conversion or cross-currency journal is supported.

## Schema

```mermaid
erDiagram
    ACCOUNTS ||--o{ ENTRIES : receives
    TRANSACTIONS ||--o{ ENTRIES : contains
    TRANSACTIONS o|--o{ TRANSACTIONS : "original to reversal drafts"
    ACCOUNTS {
        uuid id PK
        uuid owner_id "nullable"
        text name
        currency_code currency
        text kind
        entry_direction normal_balance "generated"
        timestamptz created_at
        bigint revision
    }
    TRANSACTIONS {
        uuid id PK
        text reference UK
        text description
        currency_code currency
        text state
        uuid reversal_of FK "nullable"
        timestamptz created_at
        timestamptz posted_at "nullable"
        bigint revision
    }
    ENTRIES {
        bigint id PK
        uuid transaction_id FK
        uuid account_id FK
        currency_code currency FK
        entry_direction direction
        minor_amount amount
        timestamptz created_at
    }
```

Both entry foreign keys include currency, as does the optional reversal link.
Composite unique keys on (id,currency) support those references. UUID primary
keys support account and journal lookup. The partial owner/currency index
enforces wallet uniqueness. Reference uniqueness provides lookup. The posted
history index supports descending posted_at and UUID pagination. Posting time
is statement time during the transition, not a guarantee of commit order.
The transaction entry index supports validation and the account/id index
supports per-account scans. The partial reversal index allows multiple drafts
but at most one posted reversal per original. PostgreSQL supplies gen_random_uuid
without an extension.

## Posting and correction

1. Insert a draft with a unique, nonblank reference and one supported currency.
2. Append positive debit and credit entries. Each insertion updates the draft's
   revision. Incorrect drafts can be voided and replaced under a new reference.
3. Update state to posted. The database sets posted_at and immediately checks
   at least two distinct accounts, equal totals, any reversal and balance bounds.
   Failure aborts the statement. Use a single explicit SQL transaction around all
   three steps for all-or-nothing creation. A previously committed draft survives
   a failed posting attempt.
4. Posted and void headers are terminal. Entries cannot be edited or deleted,
   even in drafts. Truncation is guarded. Account ownership and classification
   are fixed. A correction uses a new journal with reversal_of pointing to a
   posted journal and exactly the opposite multiset of account, amount and side.
   Ordinary funding limits still apply to reversals.

PostgreSQL row updates serialize entry insertion and sealing on the journal.
Posting updates account revisions in UUID order before checking derived balances.
The revisions are concurrency markers with no monetary meaning. Under READ
COMMITTED the trigger sees earlier committed postings after waiting. Stale
snapshots at higher isolation can cause serialization failures. Future writers
must retry whole transactions on 40001 or 40P01 with bounded backoff. No public retry
or business API is provided here.

## Balances and reconciliation

The account_balances view sums posted normal-side amounts minus opposite-side
amounts, with zero for an empty account. Draft and void entries have no effect.
Available equals posted today. Future holds will reduce availability without
rewriting posted history. There is no independent balance column to synchronize.
For reconciliation, compare the view with a fresh per-account fold of posted
lines in the same snapshot and check for broken journals with this query.
Expect no rows.

```sql
SELECT t.id, t.currency
FROM transactions t LEFT JOIN entries e ON e.transaction_id=t.id
WHERE t.state='posted'
GROUP BY t.id,t.currency
HAVING count(DISTINCT e.account_id)<2
    OR sum(CASE WHEN e.direction='debit' THEN e.amount ELSE -e.amount END)<>0;
```

## Reproducible demonstration

Export the local environment as in README. Run `make migrate-up` and
`make migrate-status` for development. Run `make test-ledger` to reproduce
[the SQL fixture](../cmd/migrate/ledger_test.go) in a separate, disposable
database. It exercises clean up, repeated up, status, one down and reapplication.
The down command requires explicit confirmation as described in DEPLOYMENT.md.

| Synthetic journal | Debit | Credit | Alice | Bob | Cash |
|---|---|---|---:|---:|---:|
| fund, draft | Cash 10000 | Alice 10000 | 0 | 0 | 0 |
| fund, posted | Cash 10000 | Alice 10000 | 10000 | 0 | 10000 |
| move | Alice 2500 | Bob 2500 | 7500 | 2500 | 10000 |
| bad, rejected with 23514 | Cash 10 | Alice 9 | 7500 | 2500 | 10000 |
| undo, reverses move | Bob 2500 | Alice 2500 | 10000 | 0 | 10000 |

All table values are paise. The fixture also checks state snapshots after
rejections, explicit rollback and concurrent posting. Tests require CREATEDB.
Full-history aggregation can become expensive. Operational reconciliation,
authorization, pending holds and settlement remain future
work. Privileged database administrators can bypass trigger protection.

## Go persistence

Use [the internal store](PERSISTENCE.md) for complete journal writes and
reversals. Migration 2 retains the original accounting rules and gives
posting failures stable constraint identifiers. The store retries only
confirmed serialization and deadlock aborts. It has no public financial routes.

## Wallet posting limits
A sandbox deposit debits the currency settlement asset and credits the owner
liability in one Execute call. The Go store caps journals at 100 entries,
including reversals. Reads request 101 to detect overflow. SQL accounting
rules remain unchanged. See [WALLET.md](WALLET.md) for verification.

## Internal transfer
A transfer debits the sender liability and credits the recipient liability
in one currency. No asset moves. Both rows are locked in ascending UUID
order until completion. Exact-balance spending is valid. Check destination
headroom before posting and retain the database range guard. A reversal
uses an inverse journal subject to the same nonnegative balance rule.
See [TRANSFERS.md](TRANSFERS.md).

## Durable financial outcomes
The HTTP mutation lock precedes account locks. The receipt and journal share
the same transaction including deferred integrity checks. Mutation results
link to the original journal. A replay never adds entries or changes balances.
Compensating reversals preserve the original receipt.
