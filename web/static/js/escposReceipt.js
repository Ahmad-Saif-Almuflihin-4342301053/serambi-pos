/**
 * Builder payload ESC/POS (base64) untuk printer thermal Bluetooth (#92).
 */

export function buildEscPosReceiptBase64({ store = {}, order = null, columns = 32, test = false } = {}) {
  const width = Number(columns) === 48 ? 48 : 32;
  const clean = (txt) =>
    String(txt ?? '')
      .replace(/[·•]/g, '-')
      .replace(/×/g, 'x')
      .replace(/[−—–]/g, '-')
      .replace(/[^\x20-\x7E]/g, ' ');
  const rp = (n) => `Rp ${Math.round(Number(n) || 0).toLocaleString('id-ID')}`;
  const lr = (left, right) => {
    const l = clean(left);
    const r = clean(right);
    const gap = Math.max(1, width - l.length - r.length);
    return `${l}${' '.repeat(gap)}${r}\n`;
  };
  const sep = `${'-'.repeat(width)}\n`;

  const ESC_INIT = '\x1B@';
  const ALIGN_CENTER = '\x1Ba\x01';
  const ALIGN_LEFT = '\x1Ba\x00';
  const BOLD_ON = '\x1BE\x01';
  const BOLD_OFF = '\x1BE\x00';

  let out = ESC_INIT + ALIGN_CENTER + BOLD_ON + clean(store.name || 'TOKO OREN BERKAH').toUpperCase() + '\n' + BOLD_OFF;
  if (store.address) out += clean(store.address) + '\n';
  if (store.phone) out += clean(store.phone) + '\n';
  out += sep + ALIGN_LEFT;

  if (test || !order) {
    out += `TES PRINT THERMAL (${width} KOLOM)\n`;
    out += 'Printer Bluetooth siap dipakai.\n';
    out += `Waktu: ${new Date().toLocaleTimeString('id-ID')}\n`;
  } else {
    out += `Nota : ${clean(order.order_number || '-')}\n`;
    if (order.customer_name) out += `Plg  : ${clean(order.customer_name)}\n`;
    out += sep;
    for (const it of order.items || []) {
      out += clean(it.name || '') + '\n';
      const qtyLine = `${it.qty} ${it.unit || 'PCS'} x ${rp(it.unit_price)}`;
      out += lr(qtyLine, rp(Math.round((it.qty || 0) * (it.unit_price || 0))));
    }
    out += sep;
    out += BOLD_ON + lr('TOTAL', rp(order.grand_total)) + BOLD_OFF;
    if (order.paid_total > 0) out += lr('BAYAR', rp(order.paid_total));
    if (order.change_amount > 0) out += lr('KEMBALI', rp(order.change_amount));
  }

  out += sep + ALIGN_CENTER + 'Terima kasih!\n\n\n';
  if (typeof btoa === 'function') {
    return btoa(out);
  }
  return Buffer.from(out, 'ascii').toString('base64');
}
