CREATE TABLE users (
    id            UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    email         TEXT        NOT NULL UNIQUE,
    display_name  TEXT        NOT NULL,
    password_hash TEXT        NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE sessions (
    id         UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    token_hash TEXT        NOT NULL UNIQUE,
    reauthenticated_at TIMESTAMPTZ,
    issued_via TEXT        NOT NULL DEFAULT 'password'
);

CREATE TABLE events (
    id          UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id     UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title       TEXT        NOT NULL,
    description TEXT,
    start_at    TIMESTAMPTZ NOT NULL,
    end_at      TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    location    TEXT,
    url         TEXT
);

CREATE INDEX idx_events_user_id_start_at ON events (user_id, start_at);

CREATE TABLE event_shares (
    id         UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    event_id   UUID        NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    token_hash TEXT        NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_event_shares_event_id ON event_shares (event_id);

CREATE TABLE event_subscriptions (
    id         UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    event_id   UUID        NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (event_id, user_id)
);

CREATE INDEX idx_event_subscriptions_user_id ON event_subscriptions (user_id);

CREATE TABLE tags (
    id         UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT        NOT NULL,
    color      VARCHAR     NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_tags_user_id_lower_name ON tags (user_id, LOWER(name));

CREATE TABLE event_tags (
    event_id   UUID        NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    tag_id     UUID        NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    position   SMALLINT    NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (event_id, tag_id),
    UNIQUE (event_id, position)
);

CREATE INDEX idx_event_tags_tag_id ON event_tags (tag_id);

CREATE TABLE recurring_event_series (
    id             UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id        UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    pattern_type   VARCHAR     NOT NULL,
    monthly_nth    VARCHAR,
    end_type       VARCHAR     NOT NULL,
    end_until_date DATE,
    end_count      SMALLINT,
    timezone       TEXT        NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (id, user_id)
);

CREATE INDEX idx_recurring_event_series_user_id ON recurring_event_series (user_id);

CREATE TABLE recurring_series_exceptions (
    series_id     UUID        NOT NULL REFERENCES recurring_event_series(id) ON DELETE CASCADE,
    excluded_date DATE        NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (series_id, excluded_date)
);

ALTER TABLE events
    ADD COLUMN series_id UUID,
    ADD FOREIGN KEY (series_id, user_id) REFERENCES recurring_event_series (id, user_id) ON DELETE CASCADE;

CREATE INDEX idx_events_series_id ON events (series_id, start_at);

CREATE TABLE email_notifications (
    id                UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id           UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    recipient_email   TEXT        NOT NULL,
    kind              VARCHAR     NOT NULL,
    status            VARCHAR     NOT NULL,
    template_params   JSONB       NOT NULL DEFAULT '{}'::jsonb,
    attempt_count     SMALLINT    NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    requested_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    next_attempt_at   TIMESTAMPTZ,
    sent_at           TIMESTAMPTZ,
    last_failure_code VARCHAR,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((status = 'pending' AND next_attempt_at IS NOT NULL) OR (status <> 'pending' AND next_attempt_at IS NULL)),
    CHECK (status <> 'sent' OR sent_at IS NOT NULL),
    CHECK (status <> 'failed' OR last_failure_code IS NOT NULL),
    CHECK (status = 'pending' OR template_params = '{}'::jsonb)
);

CREATE INDEX idx_email_notifications_due ON email_notifications (next_attempt_at) WHERE status = 'pending';
CREATE INDEX idx_email_notifications_user_id_requested_at ON email_notifications (user_id, requested_at DESC);

ALTER TABLE users
    ADD COLUMN failed_login_count INTEGER NOT NULL DEFAULT 0 CHECK (failed_login_count BETWEEN 0 AND 4),
    ADD COLUMN locked_until TIMESTAMPTZ;

CREATE TABLE password_reset_tokens (
    id         UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT        NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (expires_at > created_at)
);

CREATE UNIQUE INDEX idx_password_reset_tokens_user_id ON password_reset_tokens (user_id);

ALTER TABLE users
    ALTER COLUMN password_hash DROP NOT NULL,
    ADD CONSTRAINT users_password_hash_not_empty CHECK (password_hash IS NULL OR password_hash <> '');

CREATE INDEX idx_users_lower_email ON users (lower(email));

CREATE TABLE user_identities (
    id         UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider   TEXT        NOT NULL,
    subject    TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_user_identities_provider_subject ON user_identities (provider, subject);
CREATE UNIQUE INDEX idx_user_identities_user_id_provider ON user_identities (user_id, provider);

CREATE TABLE sso_authorizations (
    state_hash    TEXT        PRIMARY KEY,
    provider      TEXT        NOT NULL,
    code_verifier TEXT        NOT NULL,
    nonce         TEXT        NOT NULL,
    expires_at    TIMESTAMPTZ NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    purpose       TEXT        NOT NULL DEFAULT 'login',
    user_id       UUID        REFERENCES users(id) ON DELETE CASCADE,
    CHECK (expires_at > created_at),
    CHECK ((purpose = 'reauth' AND user_id IS NOT NULL) OR (purpose <> 'reauth' AND user_id IS NULL))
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

CREATE TABLE email_change_requests (
    id         UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT        NOT NULL UNIQUE,
    new_email  TEXT        NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (expires_at > created_at)
);

CREATE UNIQUE INDEX idx_email_change_requests_user_id ON email_change_requests (user_id);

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

CREATE TABLE free_busy_links (
    id             UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id        UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash     TEXT        NOT NULL UNIQUE,
    recipient_note TEXT        NOT NULL DEFAULT '',
    start_date     DATE        NOT NULL,
    end_date       DATE        NOT NULL,
    weekday_mask   SMALLINT    NOT NULL,
    start_minute   SMALLINT    NOT NULL,
    end_minute     SMALLINT    NOT NULL,
    timezone       TEXT        NOT NULL,
    expires_at     TIMESTAMPTZ NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (end_date >= start_date AND end_date - start_date <= 59),
    CHECK (weekday_mask BETWEEN 1 AND 127),
    CHECK (start_minute >= 0 AND end_minute <= 1440 AND start_minute < end_minute
           AND start_minute % 30 = 0 AND end_minute % 30 = 0),
    CHECK (char_length(recipient_note) <= 50),
    CHECK (char_length(timezone) BETWEEN 1 AND 100)
);

CREATE INDEX idx_free_busy_links_user_id_created_at ON free_busy_links (user_id, created_at DESC);
