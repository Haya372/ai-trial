-- name: InsertTwoFactorChallenge :exec
INSERT INTO two_factor_challenges (token_hash, user_id, expires_at, created_at)
VALUES ($1, $2, $3, $4);

-- name: FindTwoFactorChallengeByTokenHash :one
SELECT token_hash, user_id, expires_at, created_at
FROM two_factor_challenges
WHERE token_hash = $1;

-- name: FindTwoFactorChallengeByTokenHashForUpdate :one
SELECT token_hash, user_id, expires_at, created_at
FROM two_factor_challenges
WHERE token_hash = $1
FOR UPDATE;

-- name: DeleteTwoFactorChallenge :exec
DELETE FROM two_factor_challenges WHERE token_hash = $1;

-- name: DeleteTwoFactorChallengesByUserID :exec
DELETE FROM two_factor_challenges WHERE user_id = $1;
