-- name: InsertUser :one
INSERT INTO users (email, display_name, password_hash)
VALUES ($1, $2, $3)
RETURNING id, email, display_name, created_at, updated_at;

-- name: FindUserByEmail :one
SELECT id, email, display_name, password_hash, failed_login_count, locked_until
FROM users
WHERE email = $1
LIMIT 1;

-- name: FindUserByID :one
SELECT id, email, display_name, password_hash, failed_login_count, locked_until
FROM users
WHERE id = $1
LIMIT 1;

-- name: FindUserByIDForUpdate :one
SELECT id, email, display_name, password_hash, failed_login_count, locked_until
FROM users
WHERE id = $1
FOR UPDATE;

-- name: UpdateUser :execrows
UPDATE users
SET email = $2, password_hash = $3, failed_login_count = $4, locked_until = $5
WHERE id = $1;

-- name: FindUsersByLowerEmail :many
SELECT id, email, display_name, password_hash, failed_login_count, locked_until
FROM users
WHERE lower(email) = lower(@email::text)
ORDER BY created_at, id;

-- name: InsertUserWithoutPassword :one
INSERT INTO users (email, display_name, password_hash)
VALUES ($1, $2, NULL)
RETURNING id, email, display_name, created_at, updated_at;

-- name: LockUserEmail :exec
SELECT pg_advisory_xact_lock(hashtext(lower($1::text)));

-- name: DeleteUser :execrows
DELETE FROM users WHERE id = $1;
