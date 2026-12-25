CREATE TABLE user_totp_credentials (
    user_id             UUID        PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    encrypted_secret    BYTEA       NOT NULL,
    key_version         SMALLINT    NOT NULL,
    last_used_time_step BIGINT      NOT NULL DEFAULT 0 CHECK (last_used_time_step >= 0),
    enabled_at          TIMESTAMPTZ NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE user_recovery_codes (
    id          UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id     UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash   TEXT        NOT NULL,
    key_version SMALLINT    NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_user_recovery_codes_user_id_code_hash ON user_recovery_codes (user_id, code_hash);
