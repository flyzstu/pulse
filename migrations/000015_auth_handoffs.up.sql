-- One-time handoff codes for browser-based mobile OIDC login.
-- Android WebView cannot do WebAuthn, so the app opens the system browser and
-- receives a short-lived single-use code via pulse://auth/callback; the app
-- exchanges that code for a session token over HTTPS.

CREATE TABLE auth_handoffs (
  code_hash bytea PRIMARY KEY,
  token_encrypted bytea NOT NULL,
  expires_at timestamptz NOT NULL,
  consumed_at timestamptz
);

CREATE INDEX auth_handoffs_expires_idx ON auth_handoffs(expires_at);
