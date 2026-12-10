/**
 * Alokasi batch FEFO: urut, validasi, potong stok, dan restore (#92).
 */

import { roundQty, parseRupiahInput } from './moneyInput.js';

export function sortBatchesFefo(batches) {
  if (!Array.isArray(batches)) return [];
  return [...batches].sort((a, b) => {
    const ea = a?.expiry_date || '9999-12-31';
    const eb = b?.expiry_date || '9999-12-31';
    return ea.localeCompare(eb);
  });
}

export function parseAndValidateBatches(batchRows, fallbackCost = 0, requireExpiry = true) {
  if (!Array.isArray(batchRows) || batchRows.length === 0) {
    return { error: 'Minimal isi 1 batch stok.', batches: [], totalStock: 0 };
  }
  const batches = [];
  for (let i = 0; i < batchRows.length; i += 1) {
    const r = batchRows[i];
    const expiryDate = String(r.expiry_date || '').trim();
    if (requireExpiry && !/^\d{4}-\d{2}-\d{2}$/.test(expiryDate)) {
      return { error: `Tanggal kadaluarsa batch ke-${i + 1} wajib diisi.`, batches: [], totalStock: 0 };
    }
    const qty = roundQty(String(r.remaining_qty ?? '0').replace(',', '.'));
    if (!Number.isFinite(qty) || qty < 0) {
      return { error: `Jumlah stok batch ke-${i + 1} tidak valid.`, batches: [], totalStock: 0 };
    }
    const parsedCost = parseRupiahInput(r.unit_cost);
    const unitCost = parsedCost > 0 ? parsedCost : Math.max(0, Number(fallbackCost || 0));
    const parsedSell = parseRupiahInput(r.sell_price);
    const sellPrice = parsedSell > 0 ? parsedSell : 0;
    const code =
      String(r.code || '').trim() ||
      `B-${expiryDate.replaceAll('-', '').slice(2)}-${i + 1}`;
    batches.push({
      code,
      expiry_date: expiryDate,
      remaining_qty: qty,
      unit_cost: unitCost,
      sell_price: sellPrice,
      notes: String(r.notes || '').trim(),
      received_at: r.received_at || new Date().toISOString(),
    });
  }
  const sorted = sortBatchesFefo(batches);
  const totalStock = roundQty(sorted.reduce((s, b) => s + b.remaining_qty, 0));
  return { error: '', batches: sorted, totalStock };
}

export function deductFromBatchesFefo(
  product,
  baseQty,
  refDate = new Date(),
  preferredBatchCode = null
) {
  const qtyNeeded = roundQty(Math.max(0, Number(baseQty || 0)));
  const fallbackCost = Math.max(0, Number(product?.cost_price || 0));

  if (!product || !Array.isArray(product.batches) || product.batches.length === 0) {
    if (product) {
      product.stock = roundQty(Math.max(0, Number(product.stock || 0) - qtyNeeded));
    }
    return {
      allocations: [],
      totalHpp: Math.round(qtyNeeded * fallbackCost),
      depletedWithCostChange: null,
    };
  }

  const today = new Date(refDate);
  today.setHours(0, 0, 0, 0);
  const todayMs = today.getTime();

  const sortedSellable = sortBatchesFefo(product.batches).filter((b) => {
    if (Number(b.remaining_qty || 0) <= 0) return false;
    if (!b.expiry_date) return true;
    const t = new Date(`${b.expiry_date}T00:00:00`).getTime();
    return Number.isNaN(t) || t >= todayMs;
  });

  const sellable =
    preferredBatchCode && sortedSellable.some((b) => b.code === preferredBatchCode)
      ? [
          ...sortedSellable.filter((b) => b.code === preferredBatchCode),
          ...sortedSellable.filter((b) => b.code !== preferredBatchCode),
        ]
      : sortedSellable;

  let remaining = qtyNeeded;
  let totalHpp = 0;
  const allocations = [];
  let lastDepletedCost = null;

  for (const b of sellable) {
    if (remaining <= 0) break;
    const avail = roundQty(Number(b.remaining_qty || 0));
    const take = roundQty(Math.min(remaining, avail));
    if (take <= 0) continue;

    const batchCost =
      Number.isFinite(Number(b.unit_cost)) && Number(b.unit_cost) > 0
        ? Number(b.unit_cost)
        : fallbackCost;
    b.remaining_qty = roundQty(avail - take);
    remaining = roundQty(remaining - take);
    totalHpp += take * batchCost;
    allocations.push({ code: b.code, qty: take, unit_cost: batchCost });

    if (b.remaining_qty <= 0) {
      lastDepletedCost = batchCost;
    }
  }

  if (remaining > 0) {
    totalHpp += remaining * fallbackCost;
  }

  product.stock = roundQty(
    product.batches.reduce((s, b) => s + Math.max(0, Number(b.remaining_qty || 0)), 0)
  );

  let depletedWithCostChange = null;
  if (lastDepletedCost !== null) {
    const nextSellable = sellable.find((b) => Number(b.remaining_qty || 0) > 0);
    if (nextSellable) {
      const nextCost =
        Number.isFinite(Number(nextSellable.unit_cost)) && Number(nextSellable.unit_cost) > 0
          ? Number(nextSellable.unit_cost)
          : fallbackCost;
      if (nextCost !== lastDepletedCost) {
        depletedWithCostChange = { oldCost: lastDepletedCost, newCost: nextCost };
        product.cost_price = nextCost;
      }
    }
  }

  return {
    allocations,
    totalHpp: Math.round(totalHpp),
    depletedWithCostChange,
  };
}

export function restoreToBatches(product, allocations, fallbackBaseQty = 0) {
  if (!product) return;
  if (Array.isArray(allocations) && allocations.length > 0 && Array.isArray(product.batches)) {
    for (const al of allocations) {
      const qty = roundQty(Number(al.qty || 0));
      if (qty <= 0) continue;
      const existing = product.batches.find((b) => b.code === al.code);
      if (existing) {
        existing.remaining_qty = roundQty(Number(existing.remaining_qty || 0) + qty);
      } else {
        product.batches.push({
          code: al.code,
          expiry_date: '',
          remaining_qty: qty,
          unit_cost: Number(al.unit_cost || product.cost_price || 0),
          notes: 'Dikembalikan dari Void',
          received_at: new Date().toISOString(),
        });
      }
    }
    product.stock = roundQty(
      product.batches.reduce((s, b) => s + Math.max(0, Number(b.remaining_qty || 0)), 0)
    );
    return;
  }
  product.stock = roundQty(Number(product.stock || 0) + Number(fallbackBaseQty || 0));
}
