# Foundation decisions

- Go 1.26.11 matches reference main and exceeds Episode 01's 1.26.5.
  Local toolchain 1.27.5. pgx v5.13.0 matches main and supplies pooling.
- Use standard HTTP routing and slog to keep dependencies small. Development uses
  text. Test, staging and production use JSON with service and environment fields.
- Keep database connectivity out of liveness. Bound readiness using a request-derived
  context. Require the write timeout to exceed the ping budget.
- Pin the PostgreSQL 17 Alpine image digest verified on ARM64. Host port 15432 avoids
  an existing listener on 5432. Leave Redis and NATS for their authorized chunks.
- Generate a per-installation password and require it at startup. Loopback defaults
  keep local services private to the host.
