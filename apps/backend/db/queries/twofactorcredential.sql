-- name: FindTwoFactorCredentialByUserID :many
-- The credential and its recovery codes are read in one statement so both
-- come from the same snapshot outside a transaction too. A credential with no
-- recovery codes left yields one row with NULL code columns.
SELECT c.user_id, c.encrypted_secret, c.key_version, c.last_used_time_step, c.enabled_at, c.created_at,
       r.code_hash, r.key_version AS code_key_version, r.created_at AS code_created_at
FROM user_totp_credentials c
LEFT JOIN user_recovery_codes r ON r.user_id = c.user_id
WHERE c.user_id = $1
ORDER BY r.created_at, r.id;

-- name: FindTwoFactorCredentialByUserIDForUpdate :many
-- Only the credential row is locked: every write to the recovery codes runs
-- after taking this lock (SPEC-016).
SELECT c.user_id, c.encrypted_secret, c.key_version, c.last_used_time_step, c.enabled_at, c.created_at,
       r.code_hash, r.key_version AS code_key_version, r.created_at AS code_created_at
FROM user_totp_credentials c
LEFT JOIN user_recovery_codes r ON r.user_id = c.user_id
WHERE c.user_id = $1
ORDER BY r.created_at, r.id
FOR UPDATE OF c;

-- name: InsertTwoFactorCredential :exec
INSERT INTO user_totp_credentials (user_id, encrypted_secret, key_version, last_used_time_step, enabled_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: InsertRecoveryCode :exec
INSERT INTO user_recovery_codes (user_id, code_hash, key_version, created_at)
VALUES ($1, $2, $3, $4);

-- name: UpdateTwoFactorCredentialVerification :execrows
UPDATE user_totp_credentials
SET last_used_time_step = $2, encrypted_secret = $3, key_version = $4
WHERE user_id = $1;

-- name: DeleteRecoveryCodesByUserID :exec
DELETE FROM user_recovery_codes WHERE user_id = $1;

-- name: DeleteRecoveryCode :execrows
DELETE FROM user_recovery_codes WHERE user_id = $1 AND code_hash = $2;

-- name: CountRecoveryCodesByUserID :one
SELECT COUNT(*) FROM user_recovery_codes WHERE user_id = $1;

-- name: DeleteTwoFactorCredentialByUserID :exec
DELETE FROM user_totp_credentials WHERE user_id = $1;
