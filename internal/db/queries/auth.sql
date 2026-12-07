-- name: CreateTenant :one
INSERT INTO tenants (
    slug,
    store_name,
    owner_email,
    owner_phone,
    plan_code,
    subscription_status,
    trial_ends_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: GetTenantByID :one
SELECT * FROM tenants
WHERE id = $1
LIMIT 1;

-- name: GetTenantBySlug :one
SELECT * FROM tenants
WHERE slug = $1
LIMIT 1;

-- name: CreateUser :one
INSERT INTO users (
    tenant_id,
    email,
    full_name,
    password_hash,
    role,
    is_superadmin,
    is_active
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users
WHERE lower(email) = lower($1)
LIMIT 1;

-- name: CreateAppSettings :one
INSERT INTO app_settings (
    tenant_id,
    store_name,
    store_phone
) VALUES (
    $1, $2, $3
)
RETURNING *;

-- name: GetAppSettingsByTenantID :one
SELECT * FROM app_settings
WHERE tenant_id = $1
LIMIT 1;

-- name: CreateSession :one
INSERT INTO sessions (
    tenant_id,
    user_id,
    token_hash,
    user_agent,
    ip_address,
    expires_at
) VALUES (
    $1, $2, $3, $4, $5, $6
)
RETURNING *;

-- name: GetSessionPrincipalByHash :one
SELECT
    s.id AS session_id,
    s.tenant_id,
    s.user_id,
    s.expires_at,
    u.email,
    u.full_name,
    u.role,
    u.is_superadmin,
    u.is_active AS user_is_active,
    t.slug AS tenant_slug,
    t.store_name,
    t.plan_code,
    t.subscription_status,
    t.trial_ends_at,
    t.subscription_ends_at
FROM sessions s
JOIN users u ON u.id = s.user_id AND u.tenant_id = s.tenant_id
JOIN tenants t ON t.id = s.tenant_id
WHERE s.token_hash = $1
  AND s.revoked_at IS NULL
  AND s.expires_at > NOW()
LIMIT 1;

-- name: RevokeSessionByHash :exec
UPDATE sessions
SET revoked_at = NOW()
WHERE token_hash = $1
  AND revoked_at IS NULL;

-- name: RevokeAllUserSessions :exec
UPDATE sessions
SET revoked_at = NOW()
WHERE tenant_id = $1
  AND user_id = $2
  AND revoked_at IS NULL;
