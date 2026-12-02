ALTER TABLE users
    ALTER COLUMN password_hash DROP NOT NULL,
    ADD CONSTRAINT users_password_hash_not_empty CHECK (password_hash IS NULL OR password_hash <> '');

CREATE INDEX idx_users_lower_email ON users (lower(email));
