-- name: UpsertSSOLinkRequestForUser :exec
INSERT INTO sso_link_requests (token_hash, user_id, provider, subject, email, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (user_id) DO UPDATE SET
    token_hash = EXCLUDED.token_hash,
    provider   = EXCLUDED.provider,
    subject    = EXCLUDED.subject,
    email      = EXCLUDED.email,
    expires_at = EXCLUDED.expires_at,
    created_at = EXCLUDED.created_at;

-- name: FindSSOLinkRequestByTokenHash :one
SELECT token_hash, user_id, provider, subject, email, expires_at, created_at
FROM sso_link_requests
WHERE token_hash = $1;

-- name: FindSSOLinkRequestByTokenHashForUpdate :one
SELECT token_hash, user_id, provider, subject, email, expires_at, created_at
FROM sso_link_requests
WHERE token_hash = $1
FOR UPDATE;

-- name: DeleteSSOLinkRequestByTokenHash :exec
DELETE FROM sso_link_requests WHERE token_hash = $1;

-- name: DeleteSSOLinkRequestsByUserID :exec
DELETE FROM sso_link_requests WHERE user_id = $1;

-- name: FindCurrentSSOLinkByTokenHash :one
SELECT
    r.user_id,
    r.email,
    r.expires_at,
    EXISTS (
        SELECT 1 FROM user_totp_credentials c WHERE c.user_id = r.user_id
    ) AS two_factor_enabled
FROM sso_link_requests r
WHERE r.token_hash = $1;
