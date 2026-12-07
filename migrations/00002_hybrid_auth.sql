-- +goose Up
-- Hybrid Auth: Google OAuth for OWNER + 6-digit PIN login for STAFF/MANAGER

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_email_key;
ALTER TABLE users ALTER COLUMN email DROP NOT NULL;
ALTER TABLE users ALTER COLUMN password_hash SET DEFAULT '';

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS google_sub TEXT,
    ADD COLUMN IF NOT EXISTS username TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS pin_hash TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_unique
    ON users (lower(email))
    WHERE email IS NOT NULL AND email <> '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_google_sub_unique
    ON users (google_sub)
    WHERE google_sub IS NOT NULL AND google_sub <> '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_tenant_username_unique
    ON users (tenant_id, lower(username))
    WHERE username <> '';

-- +goose Down
DROP INDEX IF EXISTS idx_users_tenant_username_unique;
DROP INDEX IF EXISTS idx_users_google_sub_unique;
DROP INDEX IF EXISTS idx_users_email_unique;

ALTER TABLE users
    DROP COLUMN IF EXISTS pin_hash,
    DROP COLUMN IF EXISTS username,
    DROP COLUMN IF EXISTS google_sub;
