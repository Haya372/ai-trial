-- SET NOT NULL fails while passwordless (SSO-created) accounts remain, so a
-- rollback never silently deletes or fabricates credentials for them.
DROP INDEX idx_users_lower_email;

ALTER TABLE users
    DROP CONSTRAINT users_password_hash_not_empty,
    ALTER COLUMN password_hash SET NOT NULL;
