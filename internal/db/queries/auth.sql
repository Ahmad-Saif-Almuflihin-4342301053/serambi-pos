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

-- name: GetTenantByOwnerEmail :one
SELECT * FROM tenants
WHERE lower(owner_email) = lower(sqlc.arg(owner_email))
LIMIT 1;

-- name: GetTenantByStoreName :one
SELECT * FROM tenants
WHERE lower(store_name) = lower(sqlc.arg(store_name))
ORDER BY created_at ASC
LIMIT 1;

-- name: AttachUserToTenantAsOwner :one
UPDATE users
SET tenant_id = sqlc.arg(tenant_id),
    role = 'OWNER',
    google_sub = COALESCE(NULLIF(sqlc.arg(google_sub)::text, ''), google_sub),
    updated_at = NOW()
WHERE id = sqlc.arg(user_id)
RETURNING *;

-- name: CreateUser :one
INSERT INTO users (
    tenant_id,
    email,
    google_sub,
    username,
    full_name,
    password_hash,
    pin_hash,
    role,
    is_superadmin,
    is_active
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users
WHERE email IS NOT NULL AND lower(email) = lower($1)
LIMIT 1;

-- name: GetUserByGoogleSub :one
SELECT * FROM users
WHERE google_sub = $1
LIMIT 1;

-- name: LinkUserGoogleSub :exec
UPDATE users
SET google_sub = $2,
    updated_at = NOW()
WHERE id = $1
  AND tenant_id = $3;

-- name: CreateStaffUser :one
INSERT INTO users (
    tenant_id,
    username,
    full_name,
    pin_hash,
    role,
    is_superadmin,
    is_active
) VALUES (
    $1, $2, $3, $4, $5, FALSE, TRUE
)
RETURNING id, tenant_id, username, full_name, role, is_active, created_at, updated_at;

-- name: ListStaffUsersByTenant :many
SELECT id, tenant_id, username, full_name, role, is_active, created_at, updated_at
FROM users
WHERE tenant_id = $1
  AND role IN ('STAFF', 'MANAGER')
ORDER BY created_at ASC;

-- name: ListPublicStaffRosterBySlug :many
SELECT u.username, u.full_name, u.role
FROM users u
JOIN tenants t ON t.id = u.tenant_id
WHERE t.slug = $1
  AND u.is_active = TRUE
  AND u.username <> ''
  AND u.pin_hash <> ''
ORDER BY u.full_name ASC;

-- name: GetStaffByTenantSlugAndUsername :one
SELECT u.*
FROM users u
JOIN tenants t ON t.id = u.tenant_id
WHERE t.slug = $1
  AND lower(u.username) = lower($2)
LIMIT 1;

-- name: UpdateStaffActiveStatus :one
UPDATE users
SET is_active = $3,
    updated_at = NOW()
WHERE id = $1
  AND tenant_id = $2
  AND role IN ('STAFF', 'MANAGER')
RETURNING id, tenant_id, username, full_name, role, is_active, created_at, updated_at;

-- name: UpdateStaffPin :one
UPDATE users
SET pin_hash = $3,
    updated_at = NOW()
WHERE id = $1
  AND tenant_id = $2
  AND role IN ('STAFF', 'MANAGER')
RETURNING id, tenant_id, username, full_name, role, is_active, created_at, updated_at;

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

-- name: UpdateAppSettings :one
UPDATE app_settings
SET store_name = $2,
    store_address = $3,
    store_phone = $4,
    qris_static_payload = $5,
    staff_payment_mode = $6,
    staff_cash_approval_limit = $7,
    cash_drop_limit = $8,
    staff_access_policy = $9,
    allowed_wifi_ip = $10,
    store_lat = $11,
    store_lng = $12,
    store_gps_radius_meters = $13,
    feature_blind_cash_shift = $14,
    feature_batch_expiry = $15,
    feature_telegram_alert = $16,
    feature_allow_negative_stock = $17,
    updated_at = NOW()
WHERE tenant_id = $1
RETURNING *;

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
    u.username,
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

-- name: RevokeOverflowUserSessions :exec
UPDATE sessions s
SET revoked_at = NOW()
WHERE s.id IN (
    SELECT s2.id
    FROM sessions s2
    WHERE s2.tenant_id = $1
      AND s2.user_id = $2
      AND s2.revoked_at IS NULL
      AND s2.expires_at > NOW()
    ORDER BY s2.created_at DESC, s2.id DESC
    OFFSET $3
);
