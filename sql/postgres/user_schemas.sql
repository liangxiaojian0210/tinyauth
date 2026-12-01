CREATE TABLE IF NOT EXISTS "users" (
    "username"      TEXT    NOT NULL PRIMARY KEY,
    "password_hash" TEXT    NOT NULL,
    "totp_secret"   TEXT    NOT NULL DEFAULT '',
    "attributes"    TEXT    NOT NULL DEFAULT '{}',
    "disabled"      BOOLEAN NOT NULL DEFAULT FALSE
);