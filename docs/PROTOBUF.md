# Protobuf v1

The source module under `api/proto` uses proto3. Each package has an explicit
Go import path under `github.com/sahilleth/Payzappgo/api/gen/go/payzappgo`.

| Package | Source | Meaning |
|---|---|---|
| payzappgo.common.v1 | [common.proto](../api/proto/payzappgo/common/v1/common.proto) | Money in exact minor units |
| payzappgo.auth.v1 | [auth.proto](../api/proto/payzappgo/auth/v1/auth.proto) | Profile, credentials, registration and session operations |
| payzappgo.wallet.v1 | [wallet.proto](../api/proto/payzappgo/wallet/v1/wallet.proto) | Wallet metadata, posted balances, entries and transfer receipts |

Each unary RPC has distinct request and response messages. UUID fields use
lowercase hyphenated nonzero UUIDs. Required strings reject empty business
values. An absent amount and zero are both invalid for deposits and transfers.
Amount uses signed int64 without floating-point intermediates. INR 100.00 is
10000 minor units. USD 25.50 is 2550. Use decimal strings for int64 values in
Protobuf JSON. A zero posted balance is valid. Transaction amounts are positive
movements with separate direction. No FX, pending funds or holds exist here.

Profile and wallet creation and posting instants use validated Timestamp values.
ListTransactions accepts an optional page_size in 1–100, default 20. Missing
cursor starts a page. Preserve next_cursor unchanged, stopping when empty.
Alternatively supply reference alone with wallet_id to investigate a posted
journal. Only the caller's wallet entries are visible. Reversals carry reversal_of.
The transfer ID is the posted journal ID. Database and transport models stay separate.

## Reproduction

Run from the repository root with Go, a POSIX shell, diff, sed and rsync.
The script installs missing or mismatched tools under ignored bin/proto.
First use needs Go module access. There are no external schema dependencies
requiring a buf.lock. Buf supplies the well-known Timestamp definition.

```sh
make proto-generate
make proto-check
make proto-lint
make proto-breaking
```

Buf v1.76.0 uses local protoc-gen-go v1.36.12 and protoc-gen-go-grpc
v1.6.2 with source-relative paths. Generated files are project source.
Never edit them directly. Generate into a temporary tree before synchronizing
the dedicated api/gen/go directory. Check regenerates and recursively compares
without replacing output. Lint checks formatting and STANDARD rules. To
format edited sources run `bin/proto/buf format api/proto -w`.

## Compatibility

The initial descriptor image [v1.binpb](../api/baseline/v1.binpb) was built
with `bin/proto/buf build -o api/baseline/v1.binpb`. There was no earlier
PayzappGo release. Keep the image frozen through normal generation. Updating
it requires separate review of the released wire contract. Never reuse field
numbers or names. Reserve both after removal. Keep v1 available when introducing
a breaking v2 change. Review semantic changes to currency, authorization,
presence and error reasons separately from schema compatibility.

The [Buf FILE comparison](https://buf.build/docs/breaking/) checks the
working module against that image. The same target changes Money.amount_minor
field 1 from int64 to string in a disposable copy and requires a diagnostic
identifying that field and type change. Both the clean comparison and the
controlled rejection passed. Fresh generation produced five Go files with
no drift.
