# Shanxi New Metals Operations

Production Go backend for operating and tracing an integrated Shanxi new-energy metals chain. It connects dolomite magnesium smelting, magnesium-zirconium master alloy batches, formed components, rail parts, alumina mother-liquor gallium extraction, gallium-arsenide substrates, associated lithium recovery, and laboratory quality disposition.

## Runtime

- Go 1.26.1 with `GOTOOLCHAIN=local`.
- SQLite with WAL mode, foreign keys, busy timeout, versioned migrations, and optimistic updates.
- Opaque bearer sessions stored only as SHA-256 hashes. Login, expiry, rotation, logout revocation, and cleanup are supported.
- Roles: `operator`, `quality_engineer`, and `chain_auditor`.
- Durable outbox workers use leases, bounded exponential retry, dead-letter state, cancellation, and restart recovery.

The database starts from an empty file. Embedded migration 1 creates related facilities, identity, lot, process, lineage, alloy, component, rail-part, quality, gallium, GaAs, lithium, audit, and outbox tables. Applied migration checksums are stored in `schema_migrations`; a changed historical migration stops startup rather than rewriting data.

## Business Flows

1. Register dolomite or another source lot, plan a process run with an idempotency key, reserve inputs atomically, authorize and execute the run, reconcile mass balance, create its output lot, and project genealogy.
2. Collect quality samples, record bounded metrics, finalize the aggregate disposition, and release eligible lots through a durable worker.
3. Follow output/input links from magnesium through master alloy, formed component, certified rail part, gallium campaign, GaAs substrate, or lithium recovery records.

Process and lot states are explicit. Illegal transitions and stale versions return conflicts. Run completion performs input consumption, output creation, lineage insertion, status changes, and outbox publication in one transaction; any intermediate error rolls everything back.

## Start

```sh
cp .env.example .env
set -a && . ./.env && set +a
GOTOOLCHAIN=local go run ./cmd/server
```

`BOOTSTRAP_PASSWORD` must meet the password policy. When supplied, startup idempotently creates the initial quality engineer. It is never written to the database in clear text. For regular operation provision additional role-specific accounts through controlled deployment tooling.

Health endpoints are public:

- `GET /health/live` proves the process is serving.
- `GET /health/ready` verifies database reachability.

Create a session with `POST /api/v1/sessions`, then send `Authorization: Bearer <token>` to protected endpoints.

## API

- `POST /api/v1/sessions`, `POST /api/v1/sessions/current/rotate`, `DELETE /api/v1/sessions/current`
- `POST /api/v1/lots`, `GET /api/v1/lots`, `GET /api/v1/lots/{id}`
- `POST /api/v1/runs`, `POST /api/v1/runs/{id}/transitions`, `POST /api/v1/runs/{id}/complete`
- `POST /api/v1/quality/samples`, `POST /api/v1/quality/samples/{id}/results`, `POST /api/v1/quality/samples/{id}/finalize`
- `GET /api/v1/trace/{lot_id}`

All error responses include a stable code, user-facing message, and request ID. Incoming `X-Request-ID` values are retained; otherwise the server creates one. Lists use cursor pagination and bounded limits.

## Verification

```sh
make test
make race
make vet
make build
docker build -t shanxi-new-metals-operations:local .
docker run --rm -p 8080:8080 -e BOOTSTRAP_PASSWORD='ChangeThis!2026' shanxi-new-metals-operations:local
```

Tests use temporary real SQLite databases. Coverage includes domain state machines, defensive copies, validation, migration idempotency, rollback, foreign keys, restart behavior, optimistic conflicts, pagination, session rotation/revocation, HTTP middleware contracts, job leasing/recovery, and context cancellation.

## Structure

- `cmd/server`: executable and container healthcheck mode.
- `internal/domain`: state machines, identities, genealogy, and material invariants.
- `internal/service`: authenticated, transactional application workflows.
- `internal/storage/sqlite`: migrations and SQL repositories.
- `internal/httpapi`: API routes, middleware, JSON errors, and health checks.
- `internal/worker`: durable job runner and quality/genealogy handlers.
- `internal/security`, `pagination`, `observability`, `config`: supporting production concerns.

Runtime data belongs under `data/` and is ignored by Git. Do not commit `.env`, tokens, database files, or logs.
