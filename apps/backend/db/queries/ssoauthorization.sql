-- name: InsertSSOAuthorization :exec
INSERT INTO sso_authorizations (state_hash, provider, code_verifier, nonce, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: FindSSOAuthorizationByStateHashForUpdate :one
SELECT state_hash, provider, code_verifier, nonce, expires_at, created_at
FROM sso_authorizations
WHERE state_hash = $1
FOR UPDATE;

-- name: DeleteSSOAuthorization :exec
DELETE FROM sso_authorizations WHERE state_hash = $1;
