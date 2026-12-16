.PHONY: help fmt vet build test test-race test-integration run-wallet infra-up infra-down infra-logs check
help:
	@echo "Wallet: test-wallet smoke-wallet"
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
	go test -tags=integration -count=1 ./internal/platform/postgres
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
	go test -tags=ledger -count=1 -v -timeout=90s ./cmd/migrate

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
	go build -o bin/wallet ./cmd/wallet
	go build -o bin/migrate ./cmd/migrate
	python3 scripts/smoke_wallet.py
