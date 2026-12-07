-- name: ReportOrderTotals :one
SELECT
    COALESCE(SUM(CASE WHEN status IN ('PAID', 'UNPAID') THEN grand_total ELSE 0 END), 0)::bigint AS recorded_revenue,
    COALESCE(SUM(CASE WHEN status IN ('PAID', 'UNPAID') THEN total_hpp ELSE 0 END), 0)::bigint AS total_hpp,
    COALESCE(SUM(CASE WHEN status = 'UNPAID' THEN GREATEST(grand_total - paid_total, 0) ELSE 0 END), 0)::bigint AS receivable_total,
    COUNT(*) FILTER (WHERE status = 'PAID')::bigint AS paid_count,
    COUNT(*) FILTER (WHERE status = 'UNPAID')::bigint AS unpaid_count,
    COUNT(*) FILTER (WHERE status = 'WAITING_APPROVAL')::bigint AS waiting_count,
    COUNT(*) FILTER (WHERE status = 'VOIDED')::bigint AS void_count,
    COALESCE(SUM(CASE WHEN status = 'VOIDED' THEN grand_total ELSE 0 END), 0)::bigint AS void_total
FROM orders
WHERE tenant_id = $1
  AND ordered_at >= $2
  AND ordered_at < $3;

-- name: ReportPaymentBreakdown :many
SELECT
    op.payment_method,
    COALESCE(SUM(op.amount), 0)::bigint AS total_amount
FROM order_payments op
JOIN orders o ON o.id = op.order_id AND o.tenant_id = op.tenant_id
WHERE op.tenant_id = $1
  AND op.status = 'CONFIRMED'
  AND o.status IN ('PAID', 'UNPAID')
  AND o.ordered_at >= $2
  AND o.ordered_at < $3
GROUP BY op.payment_method;

-- name: ReportWriteOffLoss :one
SELECT COALESCE(SUM(loss_amount), 0)::bigint AS total_loss
FROM stock_movements
WHERE tenant_id = $1
  AND movement_type = 'WRITE_OFF_DAMAGED'
  AND created_at >= $2
  AND created_at < $3;

-- name: ReportSalesMatrix :many
SELECT
    oi.product_id,
    oi.sku,
    oi.name,
    COALESCE(SUM(oi.qty * oi.conversion_qty), 0)::double precision AS qty_sold,
    COALESCE(SUM(oi.line_total), 0)::bigint AS revenue,
    COALESCE(SUM(ROUND(oi.qty * oi.unit_hpp)), 0)::bigint AS total_hpp
FROM order_items oi
JOIN orders o ON o.id = oi.order_id AND o.tenant_id = oi.tenant_id
WHERE oi.tenant_id = $1
  AND o.status IN ('PAID', 'UNPAID')
  AND o.ordered_at >= $2
  AND o.ordered_at < $3
GROUP BY oi.product_id, oi.sku, oi.name
ORDER BY revenue DESC, qty_sold DESC;

-- name: ReportLowStockProducts :many
SELECT
    id,
    sku,
    name,
    base_unit,
    current_stock,
    min_stock
FROM products
WHERE tenant_id = $1
  AND is_active = TRUE
  AND current_stock <= min_stock
ORDER BY current_stock ASC, name ASC
LIMIT 50;

-- name: ReportExpiringBatches :many
SELECT
    pb.id AS batch_id,
    pb.product_id,
    p.sku,
    p.name AS product_name,
    p.base_unit,
    pb.batch_code,
    pb.expiry_date,
    pb.remaining_qty
FROM product_batches pb
JOIN products p ON p.id = pb.product_id AND p.tenant_id = pb.tenant_id
WHERE pb.tenant_id = $1
  AND p.is_active = TRUE
  AND pb.remaining_qty > 0
  AND pb.expiry_date IS NOT NULL
  AND pb.expiry_date <= CURRENT_DATE + INTERVAL '30 days'
ORDER BY pb.expiry_date ASC
LIMIT 50;

-- name: ReportShiftsInPeriod :many
SELECT
    cs.id,
    cs.pic_name,
    cs.status,
    cs.opening_cash,
    cs.expected_cash,
    cs.actual_cash,
    cs.variance,
    cs.opened_at,
    cs.closed_at
FROM cash_shifts cs
WHERE cs.tenant_id = $1
  AND cs.opened_at >= $2
  AND cs.opened_at < $3
ORDER BY cs.opened_at DESC;
