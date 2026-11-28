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

CREATE TRIGGER update_email_notifications_updated_at
    BEFORE UPDATE ON email_notifications
    FOR EACH ROW
    EXECUTE FUNCTION update_updated_at_column();
