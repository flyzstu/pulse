ALTER TABLE delivery_attempts ADD COLUMN claimed_until timestamptz;
CREATE INDEX delivery_attempts_claim_idx ON delivery_attempts(next_attempt_at, created_at) WHERE status = 'pending';
