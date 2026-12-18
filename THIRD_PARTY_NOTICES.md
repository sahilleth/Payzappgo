# Attribution

The wallet server lifecycle, health response and Compose layout adapt
[payments](https://www.fiston.dev/code/payments.git), Episode 01
(e72c8bea942d6387911f57f80ae25ebcbbe52c49). Copyright (c) 2026 dev-marker.
The original MIT notice and full terms from main (132125d) appear in [LICENSE](LICENSE).
Go dependencies retain their respective licenses. See go.mod and go.sum for the module inventory.

The ledger migrations adapt the accounts, transactions, entries and balance
view design from payments Episode 02 (28eeb85e7088e3e2a835e8516818628e9267f2e1),
under the same MIT notice above.

The sqlc configuration, query layout and store design draw on payments Episode
03 (3a0159fbf708606025d90271500e25a527e1f265) under the same MIT notice.

The shared HTTP and logging conventions draw on payments Episode 04
(32b45e680d00f32b3fa5cb57934e8a74714a4480) under the same MIT notice.

The wallet service, synthetic funding and pagination design draw on payments
Episode 05 (b0b2c7f9b5e41fc4c69933c7e3b009222341c6c3) under the same MIT
notice. Copyright (c) 2026 dev-marker.

The wallet transfer, ordered locking and concurrent spending test designs
draw on payments Episode 06 (99d60ba450aac43adee32e1a67c8b8cbf902c1b7)
under the same MIT notice. Copyright (c) 2026 dev-marker.

The durable replay and optional Redis integration draw on payments Episode 07
(6f4e9c4ab08f81b0456c5be5f39379545246c50e) under the same MIT notice.
Copyright (c) 2026 dev-marker. The go-redis client retains its upstream license.

Chunk 08 reviewed MIT-licensed payments origin/ep08 at b0bfb000c09a00634e8c6677d5a1b1fbb2818fa7 under the attribution above. The implementation uses [golang-jwt/jwt v5.4.0](https://github.com/golang-jwt/jwt/blob/v5.4.0/LICENSE) (MIT) and [Go x/crypto v0.62.0](https://github.com/golang/crypto/blob/v0.62.0/LICENSE) (BSD-3-Clause).

## Chunk 09

The contract organization and interceptor design draw on payments Episode 09
(4fe2802e759c11276159f329d7c0250b9525a863), under the MIT notice above.
Runtime additions are google.golang.org/grpc v1.86.0, google.golang.org/protobuf
v1.36.12, google.golang.org/genproto/googleapis/rpc
v0.0.0-20260921155816-b14227669459 and golang.org/x/net v0.65.0.
Project-local generation uses Buf v1.76.0, protoc-gen-go v1.36.12 and
protoc-gen-go-grpc v1.6.2. grpcurl v1.9.4 is an optional example client.
Upstream modules and tools retain their respective license notices.

## Episode 10

Gateway routing and rate limiting were independently implemented after reviewing payments origin/ep10 (907908a). Existing reference notices remain applicable. No new modules were added. The gateway reuses go-redis/v9 v9.24.1, gRPC-Go v1.86.0, protobuf-go v1.36.12 and golang-jwt/jwt/v5 v5.4.0. The Redis fixed-window script is local code.
