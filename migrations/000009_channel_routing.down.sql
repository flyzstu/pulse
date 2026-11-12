-- Irreversible without the pre-migration database backup.
DO $$ BEGIN
    RAISE EXCEPTION 'pulse: 000009_channel_routing cannot be rolled back; restore the pre-migration backup';
END $$;
