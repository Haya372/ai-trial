-- provider has no CHECK constraint so that adding an IdP needs no migration (ADR-019).
CREATE TABLE user_identities (
    id         UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider   TEXT        NOT NULL,
    subject    TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_user_identities_provider_subject ON user_identities (provider, subject);
CREATE UNIQUE INDEX idx_user_identities_user_id_provider ON user_identities (user_id, provider);
