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
