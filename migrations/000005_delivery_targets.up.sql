CREATE TABLE delivery_targets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name varchar(100) NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    type text NOT NULL CHECK (type IN ('bark', 'ntfy', 'webhook')),
    enabled boolean NOT NULL DEFAULT true,
    config jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(config) = 'object'),
    priorities text[] NOT NULL DEFAULT ARRAY['low', 'normal', 'high', 'critical']::text[],
    channel_slugs text[] NOT NULL DEFAULT ARRAY[]::text[],
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE delivery_attempts ADD COLUMN target_id uuid REFERENCES delivery_targets(id) ON DELETE CASCADE;
CREATE INDEX delivery_attempts_target_idx ON delivery_attempts(target_id) WHERE target_id IS NOT NULL;
