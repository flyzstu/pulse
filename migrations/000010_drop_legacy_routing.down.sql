-- Irreversible without the pre-migration database backup.
DO $$ BEGIN
    RAISE EXCEPTION 'pulse: 000010_drop_legacy_routing cannot be rolled back; restore the pre-migration backup';
END $$;
