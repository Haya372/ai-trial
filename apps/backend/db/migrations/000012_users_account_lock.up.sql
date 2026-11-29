ALTER TABLE users
    ADD COLUMN failed_login_count INTEGER NOT NULL DEFAULT 0 CHECK (failed_login_count BETWEEN 0 AND 4),
    ADD COLUMN locked_until TIMESTAMPTZ;
