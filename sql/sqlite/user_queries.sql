-- name: GetUserByUsername :one
SELECT * FROM "users"
WHERE "username" = ? AND "disabled" = FALSE;

-- name: CreateUser :one
INSERT INTO "users" (
    "username",
    "password_hash",
    "totp_secret",
    "attributes",
    "disabled"
) VALUES (
    ?, ?, ?, ?, ?
)
RETURNING *;