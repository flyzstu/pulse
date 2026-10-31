# Pulse API Contract v1

## Files
- `openapi.yaml`: REST API contract (OpenAPI 3.1.0)
- `websocket-v1.schema.json`: JSON Schema 2020-12 for client/server WebSocket frames

## Frozen v1 decisions
- User model: single-user. No `user_id` appears in public API resources.
- Read state: global across all devices.
- Event sequence: global monotonic `BIGINT` sequence. Gaps are allowed; clients must never infer lost events from integer gaps.

## Protocol rules
- Dashboard/session operations use the HttpOnly session cookie.
- Message ingestion uses a source-scoped Bearer API key. The source is inferred from the credential.
- Source keys are shown only once and stored as hashes.
- Message creation requires `Idempotency-Key`.
- Message list order is `created_at DESC, id DESC`; the cursor is opaque. v1.2: cursors are not fingerprint-bound to filters — clients must reset pagination when filters change.
- Message status transitions:
  - `unread -> read`
  - `read -> unread`
  - `unread|read -> archived`
  - `archived -> unread|read`
- `DELETE /messages/{id}` is soft deletion and is distinct from archiving.
- REST is authoritative for state; WebSocket is a notification/event transport.
- Event replay uses `(after_sequence, through_sequence]`. Retention expiry returns HTTP 410 or `server.resync_required`.
- Race-free WebSocket resume: server captures high-watermark H, replays through H, buffers events above H, then switches to live delivery.
- A client advances its local sequence only after it has successfully applied the event. Duplicate event IDs must be idempotent.
- Push subscriptions must be validated against SSRF and internal-network access.

## Implementation notes
- Persist business mutation and outbox event in the same PostgreSQL transaction.
- Allocate global sequence values from a PostgreSQL sequence or identity column. Gaps on rollback are expected.
- Do not use sequence continuity as a loss detector.
- WebSocket channel subscriptions are filters only; they do not expand authorization.
- The event schema intentionally allows additional properties in event `data` to support additive evolution. Breaking changes require a new event `version`.
- Before production, validate the OpenAPI document with an OpenAPI 3.1 validator and validate representative frames against the JSON Schema.
