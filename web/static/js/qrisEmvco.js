/**
 * EMVCo QRIS Static-to-Dynamic Converter & CRC16-CCITT Utility.
 * Pure JS (zero dependency) for browser & Node.js reuse.
 */

const utf8Encoder = new TextEncoder();

/**
 * Compute CRC16-CCITT-FALSE checksum over UTF-8 bytes.
 * Polynomial: 0x1021, Initial value: 0xFFFF.
 * @param {string} str
 * @returns {string} 4-char uppercase hex checksum
 */
export function crc16Ccitt(str) {
  const bytes = utf8Encoder.encode(str);
  let crc = 0xffff;
  for (let i = 0; i < bytes.length; i += 1) {
    crc ^= bytes[i] << 8;
    for (let bit = 0; bit < 8; bit += 1) {
      if ((crc & 0x8000) !== 0) {
        crc = ((crc << 1) ^ 0x1021) & 0xffff;
      } else {
        crc = (crc << 1) & 0xffff;
      }
    }
  }
  return crc.toString(16).toUpperCase().padStart(4, '0');
}

/**
 * Parse an EMVCo TLV-encoded string into [{ tag, length, value }].
 * @param {string} payload
 * @returns {Array<{ tag: string, length: number, value: string }>}
 */
export function parseTlv(payload) {
  if (typeof payload !== 'string' || payload.trim().length < 12) {
    throw new Error('Payload QRIS tidak valid atau terlalu pendek.');
  }
  const src = payload.trim();
  const tags = [];
  let idx = 0;
  while (idx < src.length) {
    if (idx + 4 > src.length) {
      throw new Error(`Struktur TLV QRIS terpotong pada posisi ${idx}.`);
    }
    const tag = src.slice(idx, idx + 2);
    const lenStr = src.slice(idx + 2, idx + 4);
    if (!/^\d{2}$/.test(lenStr)) {
      throw new Error(`Panjang TLV tidak valid pada tag ${tag}: "${lenStr}".`);
    }
    const length = Number(lenStr);
    const start = idx + 4;
    const end = start + length;
    if (end > src.length) {
      throw new Error(`Nilai tag ${tag} melebihi panjang payload.`);
    }
    tags.push({ tag, length, value: src.slice(start, end) });
    idx = end;
  }
  return tags;
}

/**
 * Validate QRIS payload structure and CRC16 checksum (Tag 63).
 * @param {string} payload
 * @returns {{ valid: boolean, error: string|null, tags: Array }}
 */
export function validateQrisPayload(payload) {
  try {
    const clean = String(payload || '').trim();
    const tags = parseTlv(clean);
    const formatTag = tags.find((t) => t.tag === '00');
    if (!formatTag || formatTag.value !== '01') {
      return { valid: false, error: 'Tag 00 harus bernilai 01 (EMVCo).', tags };
    }
    const crcTag = tags[tags.length - 1];
    if (!crcTag || crcTag.tag !== '63' || crcTag.length !== 4) {
      return { valid: false, error: 'Tag 63 (CRC16) tidak ditemukan di akhir payload.', tags };
    }
    const expected = crc16Ccitt(clean.slice(0, -4));
    if (expected !== crcTag.value.toUpperCase()) {
      return {
        valid: false,
        error: `Checksum CRC16 tidak cocok (terbaca ${crcTag.value}, seharusnya ${expected}).`,
        tags,
      };
    }
    return { valid: true, error: null, tags };
  } catch (err) {
    return { valid: false, error: err.message, tags: [] };
  }
}

/**
 * Convert a static EMVCo QRIS payload into a dynamic QRIS payload with locked amount.
 * - Updates Tag 01 from '11' (static) to '12' (dynamic)
 * - Injects Tag 54 (transaction amount) before Tag 58 (or Tag 59 fallback)
 * - Recomputes Tag 6304 + CRC16-CCITT
 * @param {string} staticPayload
 * @param {number|string} amount
 * @returns {string}
 */
export function generateDynamicQris(staticPayload, amount) {
  const numericAmount = Math.round(Number(amount));
  if (!Number.isFinite(numericAmount) || numericAmount <= 0) {
    throw new Error('Nominal transaksi QRIS harus lebih besar dari 0.');
  }
  const validation = validateQrisPayload(staticPayload);
  if (!validation.valid) {
    throw new Error(validation.error || 'Payload QRIS statis tidak valid.');
  }

  const amountStr = String(numericAmount);
  if (amountStr.length > 13) {
    throw new Error('Nominal QRIS melebihi batas digit EMVCo.');
  }
  const tag54 = { tag: '54', length: amountStr.length, value: amountStr };

  const rebuilt = [];
  let hasTag01 = false;
  let insertedAmount = false;

  for (const item of validation.tags) {
    if (item.tag === '63' || item.tag === '54') {
      continue;
    }
    if (item.tag === '01') {
      hasTag01 = true;
      rebuilt.push({ tag: '01', length: 2, value: '12' });
      continue;
    }
    if ((item.tag === '58' || item.tag === '59') && !insertedAmount) {
      rebuilt.push(tag54);
      insertedAmount = true;
    }
    rebuilt.push(item);
  }

  if (!hasTag01) {
    rebuilt.splice(1, 0, { tag: '01', length: 2, value: '12' });
  }
  if (!insertedAmount) {
    rebuilt.push(tag54);
  }

  const body =
    rebuilt.map((t) => `${t.tag}${String(t.value.length).padStart(2, '0')}${t.value}`).join('') +
    '6304';

  return body + crc16Ccitt(body);
}

/**
 * Extract readable merchant metadata from a QRIS payload.
 * @param {string} payload
 * @returns {{ merchantName: string, merchantCity: string, nmid: string, terminal: string, isDynamic: boolean, amount: number|null }}
 */
export function extractQrisMeta(payload) {
  const meta = {
    merchantName: 'MERCHANT QRIS',
    merchantCity: '',
    nmid: '',
    terminal: '',
    isDynamic: false,
    amount: null,
  };
  try {
    const tags = parseTlv(payload);
    for (const t of tags) {
      if (t.tag === '01') meta.isDynamic = t.value === '12';
      if (t.tag === '54') meta.amount = Number(t.value);
      if (t.tag === '59') meta.merchantName = t.value;
      if (t.tag === '60') meta.merchantCity = t.value;
      if (t.tag === '51') {
        const sub = parseTlv(t.value);
        const nmidTag = sub.find((s) => s.tag === '02');
        if (nmidTag) meta.nmid = nmidTag.value;
      }
      if (t.tag === '62') {
        const sub = parseTlv(t.value);
        const termTag = sub.find((s) => s.tag === '07');
        if (termTag) meta.terminal = termTag.value;
      }
    }
  } catch {
    // Return defaults on unparseable payload
  }
  return meta;
}

/**
 * Render QR code string onto an HTMLCanvasElement using global `qrcode` (qrcode-generator).
 * Forces crisp white background & quiet zone so cameras scan reliably in Dark Mode.
 * @param {HTMLCanvasElement} canvas
 * @param {string} payload
 * @param {number} sizePx
 */
export function renderQrToCanvas(canvas, payload, sizePx = 224) {
  if (!canvas || typeof window === 'undefined' || typeof window.qrcode !== 'function') {
    return false;
  }
  const qr = window.qrcode(0, 'M');
  qr.addData(payload, 'Byte');
  qr.make();

  const count = qr.getModuleCount();
  const quiet = 3;
  const totalModules = count + quiet * 2;
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  const pixelSize = sizePx * dpr;
  const cell = Math.floor(pixelSize / totalModules);
  const exactSize = cell * totalModules;

  canvas.width = exactSize;
  canvas.height = exactSize;
  canvas.style.width = `${sizePx}px`;
  canvas.style.height = `${sizePx}px`;

  const ctx = canvas.getContext('2d');
  ctx.fillStyle = '#FFFFFF';
  ctx.fillRect(0, 0, exactSize, exactSize);
  ctx.fillStyle = '#111827';

  for (let row = 0; row < count; row += 1) {
    for (let col = 0; col < count; col += 1) {
      if (qr.isDark(row, col)) {
        ctx.fillRect((col + quiet) * cell, (row + quiet) * cell, cell, cell);
      }
    }
  }
  return true;
}
