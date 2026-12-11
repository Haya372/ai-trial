-- name: DeleteEmailChangeRequestsByUserID :exec
DELETE FROM email_change_requests WHERE user_id = $1;

-- name: InsertEmailChangeRequest :exec
INSERT INTO email_change_requests (id, user_id, token_hash, new_email, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: FindEmailChangeRequestByTokenHash :one
SELECT id, user_id, token_hash, new_email, expires_at, created_at
FROM email_change_requests
WHERE token_hash = $1;

-- name: FindEmailChangeRequestByTokenHashForUpdate :one
SELECT id, user_id, token_hash, new_email, expires_at, created_at
FROM email_change_requests
WHERE token_hash = $1
FOR UPDATE;

-- name: DeleteEmailChangeRequest :exec
DELETE FROM email_change_requests WHERE id = $1;
