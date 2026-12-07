-- name: ListCustomersByTenant :many
SELECT * FROM customers
WHERE tenant_id = $1
ORDER BY is_default DESC, name ASC;

-- name: GetCustomerByID :one
SELECT * FROM customers
WHERE id = $1 AND tenant_id = $2
LIMIT 1;

-- name: CreateCustomer :one
INSERT INTO customers (
    tenant_id,
    code,
    name,
    customer_type,
    default_tier,
    price_markup_pct,
    phone_wa,
    is_default
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
)
RETURNING *;

-- name: UpdateCustomer :one
UPDATE customers
SET name = $3,
    customer_type = $4,
    default_tier = $5,
    price_markup_pct = $6,
    phone_wa = $7,
    updated_at = NOW()
WHERE id = $1 AND tenant_id = $2
RETURNING *;

-- name: ListCustomerPricesByTenant :many
SELECT
    cp.customer_id,
    pu.product_id,
    pu.unit_name,
    cp.custom_price
FROM customer_prices cp
JOIN product_units pu ON pu.id = cp.product_unit_id AND pu.tenant_id = cp.tenant_id
WHERE cp.tenant_id = $1;

-- name: DeleteCustomerPricesByCustomer :exec
DELETE FROM customer_prices
WHERE tenant_id = $1 AND customer_id = $2;

-- name: UpsertCustomerPrice :exec
INSERT INTO customer_prices (
    tenant_id,
    customer_id,
    product_unit_id,
    custom_price
) VALUES (
    $1, $2, $3, $4
)
ON CONFLICT (tenant_id, customer_id, product_unit_id) DO UPDATE
SET custom_price = EXCLUDED.custom_price,
    updated_at = NOW();

-- name: GetProductUnitByProductAndName :one
SELECT * FROM product_units
WHERE tenant_id = $1 AND product_id = $2 AND unit_name = $3
LIMIT 1;
