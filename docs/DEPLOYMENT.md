# Local deployment

Follow the [README](../README.md) password setup and export steps. Ensure host
ports 15432 and 8081 are available. Override DB_PORT in the exported environment
and .env together if needed. Database name, user and password initialize only
on first boot. Changing .env does not rotate credentials in an existing volume.

1. Run `docker compose config >/dev/null` to validate without printing credentials.
2. Run `docker compose up -d` and `docker compose ps`. Wait for healthy or use
   `make infra-up` which waits for the health check.
3. Run `make test-integration`. The integration build tag isolates this test from
   unit tests. It uses a separate pool, pings, runs SELECT 1 and tests cancellation.
   It accepts only 127.0.0.1 in test or development and makes no schema or data changes.
4. Run `go build -o bin/wallet ./cmd/wallet` and `./bin/wallet` in the exported shell.
   Check both probes as in README.
5. On a dedicated local stack, stop PostgreSQL with `docker compose stop postgres`.
   Expect health 200 and readiness 503. Run `docker compose up -d --wait` and
   retry readiness until 200 without restarting the wallet.
6. Send SIGTERM to the wallet PID or use Ctrl-C. Expect the drain and shutdown
   messages. Use `make infra-down` when finished. The named volume persists.

No production deployment is provided.
