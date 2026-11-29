-- name: DeletePasswordResetTokensByUserID :exec
DELETE FROM password_reset_tokens WHERE user_id = $1;

-- name: InsertPasswordResetToken :exec
INSERT INTO password_reset_tokens (id, user_id, token_hash, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5);

-- name: FindPasswordResetTokenByTokenHash :one
SELECT id, user_id, token_hash, expires_at, created_at
FROM password_reset_tokens
WHERE token_hash = $1;

-- name: FindPasswordResetTokenByTokenHashForUpdate :one
SELECT id, user_id, token_hash, expires_at, created_at
FROM password_reset_tokens
WHERE token_hash = $1
FOR UPDATE;

-- name: DeletePasswordResetToken :exec
DELETE FROM password_reset_tokens WHERE id = $1;
