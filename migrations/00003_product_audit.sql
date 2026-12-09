-- +goose Up
-- Product audit trail: status audit per barang + log perubahan per field.

ALTER TABLE products
    ADD COLUMN IF NOT EXISTS is_audited BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS audited_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS audited_by UUID REFERENCES users(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_products_tenant_audited
    ON products (tenant_id, is_audited);

CREATE TABLE IF NOT EXISTS product_field_changes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    field_name TEXT NOT NULL,
    old_value TEXT NOT NULL DEFAULT '',
    new_value TEXT NOT NULL DEFAULT '',
    actor_id UUID REFERENCES users(id) ON DELETE SET NULL,
    source_context TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_product_field_changes_tenant_product
    ON product_field_changes (tenant_id, product_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS product_field_changes;
DROP INDEX IF EXISTS idx_products_tenant_audited;

ALTER TABLE products
    DROP COLUMN IF EXISTS audited_by,
    DROP COLUMN IF EXISTS audited_at,
    DROP COLUMN IF EXISTS is_audited;
