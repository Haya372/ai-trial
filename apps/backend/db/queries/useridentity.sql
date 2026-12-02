-- name: InsertUserIdentity :exec
INSERT INTO user_identities (id, user_id, provider, subject, created_at)
VALUES ($1, $2, $3, $4, $5);

-- name: FindUserIdentityByProviderSubject :one
SELECT id, user_id, provider, subject, created_at
FROM user_identities
WHERE provider = $1 AND subject = $2;

-- name: FindUserIdentityByUserIDAndProvider :one
SELECT id, user_id, provider, subject, created_at
FROM user_identities
WHERE user_id = $1 AND provider = $2;
