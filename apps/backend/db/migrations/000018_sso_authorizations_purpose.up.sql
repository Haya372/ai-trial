ALTER TABLE sso_authorizations
    ADD COLUMN purpose TEXT NOT NULL DEFAULT 'login',
    ADD COLUMN user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    ADD CHECK ((purpose = 'reauth' AND user_id IS NOT NULL) OR (purpose <> 'reauth' AND user_id IS NULL));
