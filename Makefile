.PHONY: help fmt vet build test test-race test-integration run-wallet infra-up infra-down infra-logs check
help:
	@echo 'Go: fmt vet build test test-race check'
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
