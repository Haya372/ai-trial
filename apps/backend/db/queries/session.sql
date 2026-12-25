-- name: InsertSession :one
INSERT INTO sessions (user_id, token_hash, expires_at, issued_via)
VALUES ($1, $2, $3, $4)
RETURNING id, user_id, expires_at, created_at, issued_via;

-- name: FindActiveSessionByTokenHash :one
SELECT
    s.id,
    s.user_id,
    s.expires_at,
    s.created_at,
    s.reauthenticated_at,
    s.issued_via,
    u.email,
    u.display_name
FROM sessions s
JOIN users u ON s.user_id = u.id
WHERE s.token_hash = $1 AND s.expires_at > NOW()
LIMIT 1;

-- name: DeleteSessionByTokenHash :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= NOW();

-- name: DeleteSessionsByUserID :exec
DELETE FROM sessions WHERE user_id = $1;

-- name: UpdateSession :execrows
UPDATE sessions SET reauthenticated_at = $2 WHERE id = $1;

-- name: DeleteOtherSessionsByUserID :exec
DELETE FROM sessions WHERE user_id = @user_id AND id <> @keep_id;

-- name: SessionExistsByID :one
SELECT EXISTS (SELECT 1 FROM sessions WHERE id = $1);

-- name: LockSessionByID :many
SELECT id FROM sessions WHERE id = $1 FOR KEY SHARE;
