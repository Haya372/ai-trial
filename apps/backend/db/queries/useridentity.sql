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

-- name: FindAccountByUserID :many
SELECT
    u.id,
    u.email,
    u.display_name,
    (u.password_hash IS NOT NULL)::boolean AS has_password,
    i.provider,
    i.created_at AS linked_at
FROM users u
LEFT JOIN user_identities i ON i.user_id = u.id
WHERE u.id = $1
ORDER BY i.created_at, i.provider;

-- name: DeleteUserIdentityByUserIDAndProvider :exec
DELETE FROM user_identities
WHERE user_id = $1 AND provider = $2;
