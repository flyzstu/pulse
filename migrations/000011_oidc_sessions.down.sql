ALTER TABLE sessions
    DROP COLUMN IF EXISTS id_token_encrypted,
    DROP COLUMN IF EXISTS user_subject,
    DROP COLUMN IF EXISTS user_email,
    DROP COLUMN IF EXISTS user_name;
