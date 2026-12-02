CREATE TABLE sso_authorizations (
    state_hash    TEXT        PRIMARY KEY,
    provider      TEXT        NOT NULL,
    code_verifier TEXT        NOT NULL,
    nonce         TEXT        NOT NULL,
    expires_at    TIMESTAMPTZ NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (expires_at > created_at)
);

CREATE INDEX idx_sso_authorizations_expires_at ON sso_authorizations (expires_at);

CREATE TABLE sso_link_requests (
    token_hash TEXT        PRIMARY KEY,
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider   TEXT        NOT NULL,
    subject    TEXT        NOT NULL,
    email      TEXT        NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (expires_at > created_at)
);

CREATE UNIQUE INDEX idx_sso_link_requests_user_id ON sso_link_requests (user_id);
CREATE INDEX idx_sso_link_requests_expires_at ON sso_link_requests (expires_at);
