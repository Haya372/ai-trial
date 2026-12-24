-- name: FindTwoFactorCredentialByUserID :one
SELECT user_id, encrypted_secret, key_version, last_used_time_step, enabled_at, created_at
FROM user_totp_credentials
WHERE user_id = $1;

-- name: FindTwoFactorCredentialByUserIDForUpdate :one
SELECT user_id, encrypted_secret, key_version, last_used_time_step, enabled_at, created_at
FROM user_totp_credentials
WHERE user_id = $1
FOR UPDATE;

-- name: ListRecoveryCodesByUserID :many
SELECT code_hash, key_version, created_at
FROM user_recovery_codes
WHERE user_id = $1
ORDER BY created_at, id;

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
