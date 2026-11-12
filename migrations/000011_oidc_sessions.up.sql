ALTER TABLE sessions
    ADD COLUMN id_token_encrypted text,
    ADD COLUMN user_subject varchar(255),
    ADD COLUMN user_email varchar(320),
    ADD COLUMN user_name varchar(200);
