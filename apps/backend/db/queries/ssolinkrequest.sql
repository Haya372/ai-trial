-- name: DeleteSSOLinkRequestsByUserID :exec
DELETE FROM sso_link_requests WHERE user_id = $1;

-- name: InsertSSOLinkRequest :exec
INSERT INTO sso_link_requests (token_hash, user_id, provider, subject, email, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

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
