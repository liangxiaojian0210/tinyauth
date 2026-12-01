-- name: GetUserByUsername :one
SELECT * FROM "users"
WHERE "username" = $1 AND "disabled" = FALSE;

-- name: CreateUser :one
INSERT INTO "users" (
    "username",
    "password_hash",
    "totp_secret",
    "attributes",
    "disabled"
) VALUES (
    $1, $2, $3, $4, $5
)
RETURNING *;