CREATE TABLE totp_registrations (
    user_id          UUID        PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    encrypted_secret BYTEA       NOT NULL,
    key_version      SMALLINT    NOT NULL,
    session_id       UUID        NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    expires_at       TIMESTAMPTZ NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (expires_at > created_at)
);

CREATE INDEX idx_totp_registrations_expires_at ON totp_registrations (expires_at);

CREATE TABLE two_factor_challenges (
    token_hash TEXT        PRIMARY KEY,
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (expires_at > created_at)
);

CREATE INDEX idx_two_factor_challenges_user_id ON two_factor_challenges (user_id);
CREATE INDEX idx_two_factor_challenges_expires_at ON two_factor_challenges (expires_at);
