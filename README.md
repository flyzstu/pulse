# Pulse Backend

Pulse is a single-user notification hub backend. The REST and WebSocket contracts in `docs/contracts/` are authoritative. The service is a Go modular monolith backed only by PostgreSQL.

## Implementation status

- **Phase 1 — infrastructure:** Go/Chi server, validated environment config, pgx pool, golang-migrate, slog request logging, request IDs, Prometheus, health/readiness, graceful shutdown, Docker Compose, multi-stage image, and Kubernetes manifests.
- **Phase 2 — schema:** sources, hashed API keys, channels, global-state messages, idempotency snapshots, devices, encrypted push-key columns, delivery attempts, outbox with global sequence, settings, sessions, one-time WS tickets, and event-retention watermark migrations.
- **Phase 3 — REST:** contract route groups, source-key-only ingestion, cookie session management, CSRF checks, messages and cursor listing, sources, channels, devices, push subscriptions, settings, event replay, and WS ticket issuance.
- **Phase 4 — outbox:** state-changing message/source/device/delivery operations write events in the same PostgreSQL transaction; worker uses `FOR UPDATE SKIP LOCKED`, PostgreSQL notifications, delivery claims/retries, and 30-day event retention.
- **Phase 5 — WebSocket:** one-time 60-second tickets, `/api/v1/ws?ticket=...`, schema-shaped control frames, resume/replay, channel filters, and polling from durable event history.
- **Phase 6 — Web Push:** VAPID sender, HTTPS-only endpoint validation with DNS address pinning and no redirects, encrypted subscription keys, retries, and expired-subscription cleanup.

Go unit/contract tests and opt-in PostgreSQL integration tests cover concurrent idempotency and source scoping, global read/star state, soft deletion, sequence gaps, retention/replay races, outbox rollback and sequence-lock ordering, committed-event worker processing, 250-event WebSocket resume paging, and single-use tickets. The integration suite is skipped unless the explicit `PULSE_TEST_DATABASE_URL` points to a database whose name contains `test`; it never falls back to the application database URL. Process-level worker crash/restart, concurrent WebSocket stream replacement, and an external Push provider delivery are not yet covered.

Run the DB integration suite against a dedicated disposable database:

```sh
POSTGRES_DB=pulse_test POSTGRES_PASSWORD=pulse-test-only POSTGRES_PORT=15432 docker compose -p pulse-test up -d postgres
PULSE_TEST_DATABASE_URL='postgres://pulse:pulse-test-only@localhost:15432/pulse_test?sslmode=disable' go test ./internal/integration -count=1 -v
POSTGRES_DB=pulse_test POSTGRES_PASSWORD=pulse-test-only POSTGRES_PORT=15432 docker compose -p pulse-test down -v
```

`down -v` removes only the dedicated `pulse-test` Compose project volume; do not use this command with a non-test project name.

## Local development

Requirements: Go 1.26+ and Docker Compose.

```sh
cp .env.example .env
# Set PULSE_SESSION_TOKEN and a random PULSE_DATA_ENCRYPTION_KEY (at least 32 characters).
docker compose up --build
```

The API listens on `http://localhost:8080`; `/healthz` is liveness, `/readyz` checks PostgreSQL, and `/metrics` exposes Prometheus metrics. For local HTTP development, Secure cookies require HTTPS; terminate TLS locally or use a trusted HTTPS reverse proxy.

`PULSE_SESSION_TOKEN` is a bootstrap token, not a login endpoint. It is stored as a hash and creates a session once; logout revokes it and application restarts do not reactivate it. Change the configured token to issue a replacement session. Never expose it in logs or source control.

## Configuration

| Variable | Required | Default | Purpose |
|---|---:|---|---|
| `PULSE_HTTP_ADDR` | no | `:8080` | HTTP listen address |
| `PULSE_DATABASE_URL` | yes | — | PostgreSQL connection URL |
| `PULSE_MIGRATIONS_DIR` | no | `migrations` | golang-migrate SQL migration directory |
| `PULSE_VERSION` | no | `dev` | Version reported by health endpoints |
| `PULSE_LOG_LEVEL` | no | `info` | `debug`, `info`, `warn`, or `error` |
| `PULSE_SESSION_TOKEN` | no | — | Bootstrap dashboard session token |
| `PULSE_DATA_ENCRYPTION_KEY` | required for push subscriptions | — | At least 32 characters; encrypts subscription keys at rest |
| `PULSE_VAPID_PUBLIC_KEY` | required for browser Push | — | VAPID public key |
| `PULSE_VAPID_PRIVATE_KEY` | required for browser Push | — | VAPID private key; keep secret |
| `PULSE_VAPID_SUBJECT` | no | `mailto:admin@example.com` | VAPID contact subject |
| `PULSE_SHUTDOWN_TIMEOUT_SECONDS` | no | `10` | Graceful shutdown timeout (1–300) |

## Kubernetes

Create a `pulse` Secret containing `database-url`, `session-token`, `data-encryption-key`, `vapid-public-key`, and `vapid-private-key`, then apply `deployments/kubernetes/base`. PostgreSQL is deployed and managed separately. Configure the image tag and Secret values for the cluster. WebSocket ticket query values must be redacted from ingress/access logs.

## Contract files

- `docs/contracts/openapi.yaml` — Pulse v1 REST API, with the agreed WS handshake path supplement.
- `docs/contracts/websocket-v1.schema.json` — Pulse v1 WebSocket frames.
- `docs/contracts/README.md` — frozen decisions and protocol rules.
