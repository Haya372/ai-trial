-- name: UpsertTotpRegistration :exec
-- An upsert rather than DELETE + INSERT: replacing leaves user_id unchanged,
-- so the foreign key to users is not rechecked and no lock on the users row is
-- taken while the registration row is held.
INSERT INTO totp_registrations (user_id, encrypted_secret, key_version, session_id, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id) DO UPDATE SET
    encrypted_secret = EXCLUDED.encrypted_secret,
    key_version      = EXCLUDED.key_version,
    session_id       = EXCLUDED.session_id,
    expires_at       = EXCLUDED.expires_at,
    created_at       = EXCLUDED.created_at;

-- name: FindTotpRegistrationByUserIDForUpdate :one
SELECT user_id, encrypted_secret, key_version, session_id, expires_at, created_at
FROM totp_registrations
WHERE user_id = $1
FOR UPDATE;

-- name: DeleteTotpRegistrationByUserID :exec
DELETE FROM totp_registrations WHERE user_id = $1;
