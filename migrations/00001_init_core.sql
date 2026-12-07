-- +goose Up
-- Serambi POS: 19-Table Multi-Tenant Core Schema

CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- =========================================================
-- PLATFORM (2)
-- =========================================================
CREATE TABLE tenants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    slug TEXT NOT NULL UNIQUE,
    store_name TEXT NOT NULL,
    owner_email TEXT NOT NULL,
    owner_phone TEXT NOT NULL DEFAULT '',
    plan_code TEXT NOT NULL DEFAULT 'STANDARD_100K',
    subscription_status TEXT NOT NULL DEFAULT 'TRIAL'
        CHECK (subscription_status IN ('TRIAL', 'ACTIVE', 'GRACE', 'READ_ONLY', 'SUSPENDED')),
    trial_ends_at TIMESTAMPTZ NOT NULL,
    subscription_ends_at TIMESTAMPTZ,
    media_bytes_used BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE tenant_counters (
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    counter_key TEXT NOT NULL,
    last_value BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, counter_key)
);

-- =========================================================
-- ACCESS (3)
-- =========================================================
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    email TEXT NOT NULL UNIQUE,
    full_name TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('OWNER', 'MANAGER', 'STAFF')),
    is_superadmin BOOLEAN NOT NULL DEFAULT FALSE,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_users_tenant_role ON users (tenant_id, role, is_active);

CREATE TABLE sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    user_agent TEXT NOT NULL DEFAULT '',
    ip_address TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_sessions_tenant_user ON sessions (tenant_id, user_id);
CREATE INDEX idx_sessions_expires ON sessions (expires_at) WHERE revoked_at IS NULL;

CREATE TABLE app_settings (
    tenant_id UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    store_name TEXT NOT NULL,
    store_address TEXT NOT NULL DEFAULT '',
    store_phone TEXT NOT NULL DEFAULT '',
    qris_static_payload TEXT NOT NULL DEFAULT '',
    staff_payment_mode TEXT NOT NULL DEFAULT 'HYBRID'
        CHECK (staff_payment_mode IN ('HYBRID', 'APPROVAL_ONLY', 'DIRECT_PAY')),
    staff_cash_approval_limit BIGINT NOT NULL DEFAULT 500000,
    cash_drop_limit BIGINT NOT NULL DEFAULT 1500000,
    staff_access_policy TEXT NOT NULL DEFAULT 'OFF'
        CHECK (staff_access_policy IN ('OFF', 'WIFI_ONLY', 'GPS_RADIUS', 'WIFI_OR_GPS')),
    allowed_wifi_ip TEXT NOT NULL DEFAULT '',
    store_lat DOUBLE PRECISION NOT NULL DEFAULT 0,
    store_lng DOUBLE PRECISION NOT NULL DEFAULT 0,
    store_gps_radius_meters INTEGER NOT NULL DEFAULT 50,
    feature_blind_cash_shift BOOLEAN NOT NULL DEFAULT TRUE,
    feature_batch_expiry BOOLEAN NOT NULL DEFAULT TRUE,
    feature_telegram_alert BOOLEAN NOT NULL DEFAULT FALSE,
    feature_allow_negative_stock BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- =========================================================
-- CATALOG & STOCK (5)
-- =========================================================
CREATE TABLE products (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    sku TEXT NOT NULL,
    alias TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    rack_location TEXT NOT NULL DEFAULT '',
    base_unit TEXT NOT NULL DEFAULT 'PCS',
    cost_price NUMERIC(14, 4) NOT NULL DEFAULT 0,
    current_stock NUMERIC(12, 3) NOT NULL DEFAULT 0,
    min_stock NUMERIC(12, 3) NOT NULL DEFAULT 0,
    track_expiry BOOLEAN NOT NULL DEFAULT FALSE,
    photo_key TEXT NOT NULL DEFAULT '',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, sku)
);
CREATE INDEX idx_products_tenant_active ON products (tenant_id, is_active, rack_location);
CREATE INDEX idx_products_name_trgm ON products USING GIN (name gin_trgm_ops);
CREATE INDEX idx_products_alias_trgm ON products USING GIN (alias gin_trgm_ops);

CREATE TABLE product_units (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    unit_name TEXT NOT NULL,
    conversion_qty NUMERIC(12, 3) NOT NULL CHECK (conversion_qty > 0),
    barcode TEXT,
    retail_price BIGINT NOT NULL DEFAULT 0 CHECK (retail_price >= 0),
    wholesale_min_qty NUMERIC(12, 3),
    wholesale_price BIGINT CHECK (wholesale_price IS NULL OR wholesale_price >= 0),
    UNIQUE (product_id, unit_name)
);
CREATE INDEX idx_product_units_tenant_product ON product_units (tenant_id, product_id);
CREATE UNIQUE INDEX idx_product_units_tenant_barcode ON product_units (tenant_id, barcode) WHERE barcode IS NOT NULL AND barcode <> '';

CREATE TABLE product_batches (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    batch_code TEXT NOT NULL,
    expiry_date DATE,
    initial_qty NUMERIC(12, 3) NOT NULL CHECK (initial_qty >= 0),
    remaining_qty NUMERIC(12, 3) NOT NULL CHECK (remaining_qty >= 0),
    unit_cost NUMERIC(14, 4) NOT NULL DEFAULT 0,
    custom_sell_price BIGINT CHECK (custom_sell_price IS NULL OR custom_sell_price >= 0),
    notes TEXT NOT NULL DEFAULT '',
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, product_id, batch_code)
);
CREATE INDEX idx_product_batches_fefo ON product_batches (tenant_id, product_id, expiry_date ASC NULLS LAST, received_at ASC) WHERE remaining_qty > 0;

CREATE TABLE stock_movements (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    batch_id UUID REFERENCES product_batches(id) ON DELETE SET NULL,
    movement_type TEXT NOT NULL CHECK (movement_type IN ('SALE_OUT', 'VOID_IN', 'STOCK_IN', 'WRITE_OFF_DAMAGED', 'WRITE_OFF_RETURN', 'ADJUSTMENT')),
    qty_delta NUMERIC(12, 3) NOT NULL,
    unit_cost NUMERIC(14, 4) NOT NULL DEFAULT 0,
    loss_amount BIGINT NOT NULL DEFAULT 0,
    reference_id UUID,
    reason TEXT NOT NULL DEFAULT '',
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_stock_movements_tenant_prod ON stock_movements (tenant_id, product_id, created_at DESC);

CREATE TABLE price_alerts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    message TEXT NOT NULL,
    old_cost NUMERIC(14, 4) NOT NULL DEFAULT 0,
    new_cost NUMERIC(14, 4) NOT NULL DEFAULT 0,
    resolved BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_price_alerts_tenant_open ON price_alerts (tenant_id, resolved, created_at DESC);

-- =========================================================
-- CUSTOMERS (2)
-- =========================================================
CREATE TABLE customers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    code TEXT NOT NULL,
    name TEXT NOT NULL,
    customer_type TEXT NOT NULL DEFAULT 'RETAIL' CHECK (customer_type IN ('RETAIL', 'WHOLESALE', 'B2B')),
    default_tier TEXT NOT NULL DEFAULT 'RETAIL' CHECK (default_tier IN ('RETAIL', 'WHOLESALE', 'CUSTOM', 'MARKUP', 'DISCOUNT')),
    price_markup_pct INTEGER NOT NULL DEFAULT 0,
    phone_wa TEXT NOT NULL DEFAULT '',
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, code)
);
CREATE INDEX idx_customers_tenant_name ON customers (tenant_id, name);

CREATE TABLE customer_prices (
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    customer_id UUID NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    product_unit_id UUID NOT NULL REFERENCES product_units(id) ON DELETE CASCADE,
    custom_price BIGINT NOT NULL CHECK (custom_price >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, customer_id, product_unit_id)
);

-- =========================================================
-- SHIFTS & ORDERS (6)
-- =========================================================
CREATE TABLE cash_shifts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    opened_by UUID REFERENCES users(id) ON DELETE SET NULL,
    pic_name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'CLOSED')),
    opening_cash BIGINT NOT NULL DEFAULT 0,
    expected_cash BIGINT NOT NULL DEFAULT 0,
    actual_cash BIGINT,
    variance BIGINT,
    opened_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    closed_at TIMESTAMPTZ
);
CREATE INDEX idx_cash_shifts_tenant_status ON cash_shifts (tenant_id, status, opened_at DESC);

CREATE TABLE cash_movements (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    shift_id UUID NOT NULL REFERENCES cash_shifts(id) ON DELETE CASCADE,
    movement_type TEXT NOT NULL DEFAULT 'CASH_OUT' CHECK (movement_type IN ('CASH_OUT', 'CASH_DROP')),
    amount BIGINT NOT NULL CHECK (amount > 0),
    notes TEXT NOT NULL,
    proof_key TEXT NOT NULL DEFAULT '',
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_cash_movements_tenant_shift ON cash_movements (tenant_id, shift_id, created_at DESC);

CREATE TABLE orders (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    order_number TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    customer_id UUID REFERENCES customers(id) ON DELETE SET NULL,
    customer_name TEXT NOT NULL DEFAULT 'Pembeli Umum',
    queue_label TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('PENDING', 'WAITING_APPROVAL', 'UNPAID', 'PAID', 'VOIDED')),
    channel TEXT NOT NULL DEFAULT 'POS' CHECK (channel IN ('POS', 'WHATSAPP')),
    payment_method TEXT CHECK (payment_method IS NULL OR payment_method IN ('CASH', 'QRIS', 'TRANSFER')),
    grand_total BIGINT NOT NULL DEFAULT 0,
    paid_total BIGINT NOT NULL DEFAULT 0,
    total_hpp BIGINT NOT NULL DEFAULT 0,
    cash_received BIGINT NOT NULL DEFAULT 0,
    change_amount BIGINT NOT NULL DEFAULT 0,
    cash_shift_id UUID REFERENCES cash_shifts(id) ON DELETE SET NULL,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    approved_by UUID REFERENCES users(id) ON DELETE SET NULL,
    ordered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    void_reason TEXT NOT NULL DEFAULT '',
    voided_by UUID REFERENCES users(id) ON DELETE SET NULL,
    voided_at TIMESTAMPTZ,
    UNIQUE (tenant_id, order_number),
    UNIQUE (tenant_id, idempotency_key)
);
CREATE INDEX idx_orders_tenant_status_time ON orders (tenant_id, status, ordered_at DESC);
CREATE INDEX idx_orders_tenant_time ON orders (tenant_id, ordered_at DESC);

CREATE TABLE order_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    order_id UUID NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    sku TEXT NOT NULL,
    name TEXT NOT NULL,
    unit_name TEXT NOT NULL,
    conversion_qty NUMERIC(12, 3) NOT NULL,
    qty NUMERIC(12, 3) NOT NULL CHECK (qty > 0),
    unit_price BIGINT NOT NULL,
    price_reason TEXT NOT NULL DEFAULT '',
    unit_hpp BIGINT NOT NULL DEFAULT 0,
    line_total BIGINT NOT NULL
);
CREATE INDEX idx_order_items_tenant_order ON order_items (tenant_id, order_id);

CREATE TABLE order_item_batches (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    order_item_id UUID NOT NULL REFERENCES order_items(id) ON DELETE CASCADE,
    batch_id UUID NOT NULL REFERENCES product_batches(id) ON DELETE RESTRICT,
    batch_code TEXT NOT NULL,
    qty_base NUMERIC(12, 3) NOT NULL CHECK (qty_base > 0),
    unit_cost NUMERIC(14, 4) NOT NULL DEFAULT 0
);
CREATE INDEX idx_order_item_batches_tenant_item ON order_item_batches (tenant_id, order_item_id);

CREATE TABLE order_payments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    order_id UUID NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    payment_method TEXT NOT NULL CHECK (payment_method IN ('CASH', 'QRIS', 'TRANSFER')),
    amount BIGINT NOT NULL CHECK (amount > 0),
    status TEXT NOT NULL DEFAULT 'CONFIRMED' CHECK (status IN ('CONFIRMED', 'PENDING_APPROVAL', 'REJECTED')),
    cash_shift_id UUID REFERENCES cash_shifts(id) ON DELETE SET NULL,
    recorded_by UUID REFERENCES users(id) ON DELETE SET NULL,
    approved_by UUID REFERENCES users(id) ON DELETE SET NULL,
    paid_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_order_payments_tenant_order ON order_payments (tenant_id, order_id, paid_at DESC);

-- =========================================================
-- AUDIT (1)
-- =========================================================
CREATE TABLE activity_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    actor_id UUID REFERENCES users(id) ON DELETE SET NULL,
    action TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_activity_logs_tenant_time ON activity_logs (tenant_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS activity_logs;
DROP TABLE IF EXISTS order_payments;
DROP TABLE IF EXISTS order_item_batches;
DROP TABLE IF EXISTS order_items;
DROP TABLE IF EXISTS orders;
DROP TABLE IF EXISTS cash_movements;
DROP TABLE IF EXISTS cash_shifts;
DROP TABLE IF EXISTS customer_prices;
DROP TABLE IF EXISTS customers;
DROP TABLE IF EXISTS price_alerts;
DROP TABLE IF EXISTS stock_movements;
DROP TABLE IF EXISTS product_batches;
DROP TABLE IF EXISTS product_units;
DROP TABLE IF EXISTS products;
DROP TABLE IF EXISTS app_settings;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS tenant_counters;
DROP TABLE IF EXISTS tenants;
