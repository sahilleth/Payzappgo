.PHONY: help fmt vet build test test-race test-integration run-wallet infra-up infra-down infra-logs check
help:
	@echo "Gateway: run-gateway test-gateway test-rate-limit test-gateway-integration test-gateway-concurrency smoke-gateway"
	@echo "gRPC: proto-generate proto-check proto-lint proto-breaking test-grpc test-grpc-integration test-grpc-concurrency smoke-grpc"
	@echo "Auth: auth-keys auth-db-init auth-migrate-up auth-migrate-down auth-migrate-status run-auth sqlc-auth-generate sqlc-auth-check test-auth test-auth-concurrency smoke-auth"
	@echo "Idempotency: test-idempotency test-idempotency-concurrency test-redis smoke-idempotency"
	@echo "Wallet: test-wallet smoke-wallet"
	@echo "Transfers: test-transfer test-transfer-concurrency smoke-transfer"
	@echo "Persistence: sqlc-generate sqlc-check test-store migrate-create name=example"
	@echo 'Go: fmt vet build test test-race check'
	@echo "Ledger: migrate-up migrate-status migrate-down (requires CONFIRM_DOWN) test-ledger"
	@echo 'Local: infra-up infra-logs infra-down run-wallet test-integration (export DB_PASSWORD first)'
fmt:
	go fmt ./...
vet:
	go vet ./...
build:
	go build ./...
test:
	go test -count=1 ./...
test-race:
	go test -race ./...
test-integration:
	go test -race -tags=integration -count=1 ./internal/platform/postgres
run-wallet:
	go run ./cmd/wallet
infra-up:
	docker compose up -d --wait
infra-down:
	docker compose down
infra-logs:
	docker compose logs -f postgres
check: vet build test test-race

.PHONY: migrate-up migrate-down migrate-status test-ledger
migrate-up migrate-down migrate-status:
	go run ./cmd/migrate $(@:migrate-%=%)
test-ledger:
	go test -race -tags=ledger -count=1 -v -timeout=90s ./cmd/migrate

.PHONY: sqlc-generate sqlc-check test-store migrate-create
sqlc-generate:
	sh scripts/sqlc.sh generate
sqlc-check:
	sh scripts/sqlc.sh check
test-store:
	go test -count=1 -race -tags=store -timeout=90s -v ./cmd/migrate ./internal/ledger
migrate-create:
	go run ./cmd/migrate create

.PHONY: test-wallet smoke-wallet
test-wallet:
	go test -race -count=1 -tags=wallet -timeout=90s -v ./cmd/migrate ./internal/wallet ./cmd/wallet
smoke-wallet:
	go build -race -o bin/wallet ./cmd/wallet
	go build -o bin/migrate ./cmd/migrate
	python3 scripts/smoke_wallet.py

.PHONY: test-transfer test-transfer-concurrency smoke-transfer
test-transfer:
	go test -race -count=1 -tags=wallet -timeout=90s -v -run '^TestTransfer' ./cmd/migrate ./internal/wallet ./internal/ledger ./internal/platform/config
test-transfer-concurrency:
	go test -race -count=2 -tags=wallet -timeout=120s -v -run '^TestTransfer(Concurrent|Deadlock)' ./cmd/migrate
smoke-transfer:
	go build -race -o bin/wallet ./cmd/wallet
	go build -o bin/migrate ./cmd/migrate
	python3 scripts/smoke_wallet.py --transfer

.PHONY: test-idempotency test-idempotency-concurrency test-redis smoke-idempotency
test-idempotency:
	go test -race -count=1 -tags=wallet -timeout=90s -v -run '^TestIdem' ./cmd/migrate ./internal/platform/idempotency ./internal/wallet
test-idempotency-concurrency:
	go test -race -count=2 -tags=wallet -timeout=90s -v -run '^TestIdempotency' ./cmd/migrate
test-redis:
	go test -race -count=1 -tags=redis -timeout=90s -v ./internal/platform/redis
smoke-idempotency:
	go build -race -o bin/wallet ./cmd/wallet
	go build -o bin/migrate ./cmd/migrate
	python3 -B scripts/smoke_wallet.py --idempotency

.PHONY: auth-keys auth-db-init auth-migrate-up auth-migrate-down auth-migrate-status run-auth sqlc-auth-generate sqlc-auth-check test-auth test-auth-concurrency smoke-auth
auth-keys:
	go run ./cmd/authkeys
auth-db-init:
	go run ./cmd/migrate auth-init
auth-migrate-up auth-migrate-down auth-migrate-status:
	go run ./cmd/migrate auth-$(@:auth-migrate-%=%)
run-auth:
	go run ./cmd/auth
sqlc-auth-generate:
	sh scripts/sqlc.sh generate auth
sqlc-auth-check:
	sh scripts/sqlc.sh check auth
test-auth:
	go test -race -count=1 -tags=auth -timeout=180s -v ./internal/auth ./internal/platform/authn ./cmd/migrate
test-auth-concurrency:
	go test -race -count=2 -tags=auth -timeout=240s -v -run 'TestAuthConcurrent' ./cmd/migrate ./internal/auth
smoke-auth:
	go build -race -o bin/auth ./cmd/auth
	go build -race -o bin/wallet ./cmd/wallet
	go build -o bin/migrate ./cmd/migrate
	go build -o bin/authkeys ./cmd/authkeys
	python3 -B scripts/smoke_auth.py

.PHONY: proto-generate proto-check proto-lint proto-breaking test-grpc test-grpc-integration test-grpc-concurrency smoke-grpc
proto-generate proto-check proto-lint proto-breaking:
	sh scripts/proto.sh $(@:proto-%=%)
test-grpc:
	go test -race -count=1 ./internal/platform/... ./internal/auth ./internal/wallet
test-grpc-integration test-grpc-concurrency smoke-grpc:
	go build -race -o bin/auth ./cmd/auth
	go build -race -o bin/wallet ./cmd/wallet
	go build -o bin/migrate ./cmd/migrate
	go build -o bin/authkeys ./cmd/authkeys
	go test -race -tags=grpcintegration -count=1 -timeout=180s -v ./internal/grpctest

.PHONY: run-gateway test-gateway test-rate-limit test-gateway-integration test-gateway-concurrency smoke-gateway
run-gateway:
	go run ./cmd/gateway
test-gateway:
	go test -race -count=1 ./internal/gateway ./internal/platform/config
test-rate-limit:
	go test -race -count=1 -tags=limiter -v ./internal/platform/redis
test-gateway-integration test-gateway-concurrency smoke-gateway:
	go build -race -o bin/gateway ./cmd/gateway
	go build -race -o bin/auth ./cmd/auth
	go build -race -o bin/wallet ./cmd/wallet
	go build -o bin/migrate ./cmd/migrate
	go build -o bin/authkeys ./cmd/authkeys
	go test -race -tags=grpcintegration,gatewayintegration -run '^TestGateway' -count=1 -timeout=300s -v ./internal/grpctest
