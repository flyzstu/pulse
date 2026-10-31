DROP INDEX IF EXISTS delivery_attempts_claim_idx;
ALTER TABLE delivery_attempts DROP COLUMN IF EXISTS claimed_until;
