CREATE TABLE event_retention (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    expired_through_sequence bigint NOT NULL DEFAULT 0 CHECK (expired_through_sequence >= 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO event_retention (singleton, expired_through_sequence) VALUES (true, 0);
