/**
 * Satuan jual & aturan harga murni (mirror server, anti-bocor) (#92).
 */

import { roundQty, parseRupiahInput } from './moneyInput.js';

// Full standard units verified from real store backup + KG for loose weight
export const STORE_UNITS = Object.freeze([
  'PCS',
  'PAK',
  'BUNGKUS',
  'SACHET',
  'BTL',
  'LEMBAR',
  'SLOP',
  'DUS',
  'BOX',
  'RENTENG',
  'IKAT',
  'BAL',
  'ROLL',
  'TUMPUK',
  'LUSIN',
  'SAK',
  'KG',
  'GRAM',
  'ONS',
  'LITER',
  'ML',
  'METER',
]);

export function parseAndValidateUnits(unitRows) {
  if (!Array.isArray(unitRows) || unitRows.length === 0) {
    return { error: 'Minimal harus ada 1 satuan jual.', units: [], baseUnit: 'PCS' };
  }

  const seen = new Set();
  const units = [];
  const baseRow = unitRows.find((r) => roundQty(String(r.conversion ?? '1').replace(',', '.')) === 1);
  const baseRetail = baseRow ? parseRupiahInput(baseRow.retail_price) : 0;

  for (let i = 0; i < unitRows.length; i += 1) {
    const row = unitRows[i];
    const unitName = String(row.unit || '')
      .trim()
      .toUpperCase();
    if (!unitName) {
      return { error: `Nama satuan ke-${i + 1} wajib diisi (mis. PAK, DUS, SLOP).`, units: [], baseUnit: 'PCS' };
    }
    if (seen.has(unitName)) {
      return { error: `Satuan "${unitName}" ganda. Gunakan nama satuan yang berbeda.`, units: [], baseUnit: 'PCS' };
    }
    seen.add(unitName);

    const conversion = roundQty(String(row.conversion ?? '1').replace(',', '.'));
    if (!Number.isFinite(conversion) || conversion <= 0) {
      return { error: `Isi / konversi untuk satuan ${unitName} harus lebih dari 0.`, units: [], baseUnit: 'PCS' };
    }

    let retail = parseRupiahInput(row.retail_price);
    if (retail <= 0 && conversion > 1 && baseRetail > 0) {
      retail = Math.round(baseRetail * conversion);
    }
    if (retail <= 0) {
      return { error: `Harga normal satuan ${unitName} wajib diisi > Rp 0.`, units: [], baseUnit: 'PCS' };
    }

    const wsMinRaw = String(row.wholesale_min_qty ?? '').trim();
    const wsPriceRaw = String(row.wholesale_price ?? '').trim();
    let wsMin = null;
    let wsPrice = null;

    if (wsMinRaw !== '' || wsPriceRaw !== '') {
      wsPrice = parseRupiahInput(wsPriceRaw);
      wsMin = wsMinRaw === '' ? null : roundQty(wsMinRaw.replace(',', '.'));
      if (wsPrice <= 0 || wsPrice >= retail) {
        return {
          error: `Harga grosir ${unitName} harus lebih murah dari harga normal (Rp ${retail.toLocaleString('id-ID')}).`,
          units: [],
          baseUnit: 'PCS',
        };
      }
      if (wsMin !== null && (!Number.isFinite(wsMin) || wsMin < 2)) {
        return {
          error: `Minimal beli grosir ${unitName} minimal 2 (atau kosongkan jika khusus langganan).`,
          units: [],
          baseUnit: 'PCS',
        };
      }
    }

    units.push({
      unit: unitName,
      conversion,
      barcode: row.barcode || null,
      retail_price: retail,
      wholesale_min_qty: wsMin,
      wholesale_price: wsPrice,
    });
  }

  const baseUnitRow =
    units.find((u) => u.conversion === 1) ||
    [...units].sort((a, b) => a.conversion - b.conversion)[0];

  return { error: '', units, baseUnit: baseUnitRow.unit };
}

/**
 * Pure server-mirrored pricing rule (anti-bocor: STAFF cannot override price or toggle wholesale).
 */
export function resolveUnitPrice(unitObj, qty = 1, customer = null, productId = null) {
  if (!unitObj) return { price: 0, isWholesale: false, reason: '' };
  const basePrice = Math.max(0, Number(unitObj.retail_price ?? unitObj.price ?? 0));

  // 1. Customer-specific per-product+unit custom price (e.g. SPPG custom price list)
  if (customer && productId != null && customer.custom_prices) {
    const exactKey = `${productId}:${unitObj.unit}`;
    const customPrice = Number(customer.custom_prices[exactKey] || 0);
    if (customPrice > 0) {
      return {
        price: customPrice,
        isWholesale: false,
        reason: `Khusus ${customer.name}`,
      };
    }
  }

  // 2. Customer-specific default markup/discount percentage (e.g. SPPG +10%)
  const markupPct = Number(customer?.price_markup_pct || 0);
  if (customer && Number.isFinite(markupPct) && markupPct !== 0 && basePrice > 0) {
    const raw = basePrice * (1 + markupPct / 100);
    const adjusted = basePrice >= 1000 ? Math.round(raw / 100) * 100 : Math.round(raw);
    const sign = markupPct > 0 ? '+' : '';
    return {
      price: Math.max(0, adjusted),
      isWholesale: false,
      reason: `${customer.name} (${sign}${markupPct}%)`,
    };
  }

  const wsPrice = Number(unitObj.wholesale_price || 0);
  const wsMin = Number(unitObj.wholesale_min_qty || 0);
  const q = Number(qty || 0);

  if (wsPrice > 0 && wsPrice < basePrice) {
    if (wsMin > 0 && q >= wsMin) {
      return {
        price: wsPrice,
        isWholesale: true,
        reason: `Grosir ≥ ${wsMin} ${unitObj.unit}`,
      };
    }
    if (customer?.default_tier === 'WHOLESALE') {
      return {
        price: wsPrice,
        isWholesale: true,
        reason: 'Harga Langganan',
      };
    }
  }

  return { price: basePrice, isWholesale: false, reason: '' };
}
