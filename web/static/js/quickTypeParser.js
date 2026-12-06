/**
 * Smart Quick-Type Parser & Local Catalog Matcher (< 2 KB, zero dependencies).
 * Supports natural cashier input without dropdown bloat, e.g.:
 *   "2 dus cup", "cup 2 dus", "3 renceng kopi", "0.5 kg gula", "10 pak mika-2c"
 */

export const UNIT_ALIASES = Object.freeze({
  pcs: 'PCS',
  pc: 'PCS',
  bh: 'PCS',
  buah: 'PCS',
  biji: 'PCS',
  bijian: 'PCS',
  pak: 'PAK',
  pack: 'PAK',
  ktg: 'PAK',
  kantong: 'PAK',
  slop: 'SLOP',
  slp: 'SLOP',
  dus: 'DUS',
  dos: 'DUS',
  krt: 'DUS',
  karton: 'DUS',
  box: 'BOX',
  kotak: 'BOX',
  renteng: 'RENTENG',
  renceng: 'RENTENG',
  rcg: 'RENTENG',
  rtg: 'RENTENG',
  bungkus: 'BUNGKUS',
  bks: 'BUNGKUS',
  lusin: 'LUSIN',
  lsn: 'LUSIN',
  kg: 'KG',
  kilo: 'KG',
  sak: 'SAK',
  rol: 'ROL',
  roll: 'ROLL',
  tumpuk: 'TUMPUK',
  tmp: 'TUMPUK',
  ikat: 'IKAT',
  ikt: 'IKAT',
  bal: 'BAL',
});

const NUM_RE = /^(?:\d+(?:[.,]\d+)?)$/;

function toPositiveNumber(token) {
  if (!NUM_RE.test(token)) return null;
  const val = Number(token.replace(',', '.'));
  return Number.isFinite(val) && val > 0 ? val : null;
}

export function normalizeUnit(token) {
  if (!token) return null;
  const key = String(token).trim().toLowerCase();
  return UNIT_ALIASES[key] || null;
}

/**
 * Parse natural cashier search input into { qty, unitHint, query, hasExplicitQty }.
 * @param {string} rawInput
 * @returns {{ qty: number, unitHint: string|null, query: string, hasExplicitQty: boolean, raw: string }}
 */
export function parseQuickType(rawInput) {
  const raw = String(rawInput ?? '').trim();
  if (!raw) {
    return { qty: 1, unitHint: null, query: '', hasExplicitQty: false, raw: '' };
  }

  const tokens = raw.split(/\s+/);

  // Pattern 1: "<qty>x <query>" or "<qty>* <query>" (e.g. "3x mika")
  const mulMatch = tokens[0].match(/^(\d+(?:[.,]\d+)?)[xX*]$/);
  if (mulMatch && tokens.length >= 2) {
    const qty = toPositiveNumber(mulMatch[1]);
    if (qty) {
      const maybeUnit = normalizeUnit(tokens[1]);
      if (maybeUnit && tokens.length >= 3) {
        return {
          qty,
          unitHint: maybeUnit,
          query: tokens.slice(2).join(' '),
          hasExplicitQty: true,
          raw,
        };
      }
      return {
        qty,
        unitHint: null,
        query: tokens.slice(1).join(' '),
        hasExplicitQty: true,
        raw,
      };
    }
  }

  // Pattern 2: "<qty> <unit> <query>" (e.g. "2 dus 120ml", "0.5 kg gula", "3 renceng kopi")
  if (tokens.length >= 3) {
    const leadQty = toPositiveNumber(tokens[0]);
    const leadUnit = normalizeUnit(tokens[1]);
    if (leadQty && leadUnit) {
      return {
        qty: leadQty,
        unitHint: leadUnit,
        query: tokens.slice(2).join(' '),
        hasExplicitQty: true,
        raw,
      };
    }
  }

  // Pattern 3: "<query> <qty> <unit>" (e.g. "cup 2 dus", "120ml 2 dus")
  if (tokens.length >= 3) {
    const tailQty = toPositiveNumber(tokens[tokens.length - 2]);
    const tailUnit = normalizeUnit(tokens[tokens.length - 1]);
    if (tailQty && tailUnit) {
      return {
        qty: tailQty,
        unitHint: tailUnit,
        query: tokens.slice(0, -2).join(' '),
        hasExplicitQty: true,
        raw,
      };
    }
  }

  // Pattern 4: "<qty> <unit>" only without query (e.g. "2 dus")
  if (tokens.length === 2) {
    const leadQty = toPositiveNumber(tokens[0]);
    const leadUnit = normalizeUnit(tokens[1]);
    if (leadQty && leadUnit) {
      return { qty: leadQty, unitHint: leadUnit, query: '', hasExplicitQty: true, raw };
    }
  }

  // Pattern 5: "<qty> <query>" without explicit unit when query does not start with a digit
  if (tokens.length >= 2) {
    const leadQty = toPositiveNumber(tokens[0]);
    if (leadQty && !/^\d/.test(tokens[1])) {
      return {
        qty: leadQty,
        unitHint: null,
        query: tokens.slice(1).join(' '),
        hasExplicitQty: true,
        raw,
      };
    }
  }

  return { qty: 1, unitHint: null, query: raw, hasExplicitQty: false, raw };
}

function scoreProduct(product, queryLower, unitHint) {
  const skuLower = product.sku.toLowerCase();
  const aliasLower = (product.alias || '').toLowerCase();
  const aliasTokens = aliasLower
    .split(/[,/]+/)
    .map((t) => t.trim())
    .filter(Boolean);
  const nameLower = product.name.toLowerCase();
  const rackLower = (product.rack || '').toLowerCase();
  const units = product.units || [];

  let barcodeUnit = null;
  for (const u of units) {
    if (u.barcode && u.barcode.toLowerCase() === queryLower) {
      barcodeUnit = u;
      break;
    }
  }
  if (barcodeUnit) {
    return { score: 1000, barcodeUnit };
  }

  if (!queryLower) {
    // Allow browsing items matching unitHint if user only typed "2 dus"
    const hasUnit = unitHint && units.some((u) => u.unit.toUpperCase() === unitHint);
    return { score: hasUnit ? 120 : 0, barcodeUnit: null };
  }

  if (skuLower === queryLower) return { score: 900, barcodeUnit: null };
  if (aliasTokens.includes(queryLower)) return { score: 850, barcodeUnit: null };
  if (skuLower.startsWith(queryLower)) return { score: 700, barcodeUnit: null };
  if (aliasTokens.some((t) => t.startsWith(queryLower))) return { score: 650, barcodeUnit: null };
  if (skuLower.includes(queryLower)) return { score: 520, barcodeUnit: null };
  if (aliasLower && aliasLower.includes(queryLower)) return { score: 480, barcodeUnit: null };
  if (nameLower.startsWith(queryLower)) return { score: 420, barcodeUnit: null };
  if (nameLower.includes(queryLower)) return { score: 320, barcodeUnit: null };

  const words = queryLower.split(/\s+/).filter(Boolean);
  const haystack = `${skuLower} ${aliasLower} ${nameLower} ${rackLower}`;
  if (words.length > 0 && words.every((w) => haystack.includes(w))) {
    return { score: 220, barcodeUnit: null };
  }
  return { score: 0, barcodeUnit: null };
}

/**
 * Match products in memory using Smart Quick-Type input.
 * If bare input like "18 vins" has no explicit unit and matches directly as-is,
 * direct match takes precedence over interpreting leading digits as qty.
 * @param {Array} products
 * @param {string} rawInput
 * @param {number} limit
 */
export function matchCatalog(products, rawInput, limit = 8) {
  const clean = String(rawInput ?? '').trim();
  if (!clean) {
    return products
      .filter((p) => p.is_active !== false)
      .slice(0, limit)
      .map((product) => ({
        product,
        selectedUnit: product.units[0],
        qty: 1,
        unitMatched: false,
        score: 10,
      }));
  }

  const parsed = parseQuickType(clean);
  const queryLower = parsed.query.toLowerCase();
  const results = [];

  for (const product of products) {
    if (product.is_active === false) continue;

    // Check literal match first if there was no explicit unit (handles SKUs like "18 VINS")
    let usedParsed = parsed;
    let evalResult = scoreProduct(product, queryLower, parsed.unitHint);

    if (parsed.hasExplicitQty && !parsed.unitHint) {
      const literalEval = scoreProduct(product, clean.toLowerCase(), null);
      if (literalEval.score >= 520 && literalEval.score >= evalResult.score) {
        evalResult = literalEval;
        usedParsed = { qty: 1, unitHint: null, query: clean, hasExplicitQty: false, raw: clean };
      }
    }

    if (evalResult.score <= 0) continue;

    const units = product.units || [];
    let selectedUnit = evalResult.barcodeUnit || null;
    let unitMatched = Boolean(selectedUnit);

    if (!selectedUnit && usedParsed.unitHint) {
      selectedUnit =
        units.find((u) => u.unit.toUpperCase() === usedParsed.unitHint.toUpperCase()) || null;
      unitMatched = Boolean(selectedUnit);
    }
    if (!selectedUnit) {
      selectedUnit = units[0];
    }

    const boost = unitMatched ? 40 : 0;
    results.push({
      product,
      selectedUnit,
      qty: usedParsed.qty,
      unitMatched,
      score: evalResult.score + boost,
    });
  }

  results.sort((a, b) => b.score - a.score || a.product.name.localeCompare(b.product.name));
  return results.slice(0, limit);
}
