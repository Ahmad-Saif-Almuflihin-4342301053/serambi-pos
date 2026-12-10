/**
 * Helper parsing & format angka: qty desimal 3 digit dan input rupiah utuh.
 * Modul bersama tanpa dependensi (#92).
 */

export function roundQty(n) {
  return Math.round(Number(n) * 1000) / 1000;
}

export function parseRupiahInput(val) {
  const digits = String(val ?? '').replace(/[^0-9]/g, '');
  return digits ? Math.max(0, parseInt(digits, 10)) : 0;
}

/**
 * Tampilan nominal rupiah dengan pemisah ribuan titik (".").
 * Ekstraksi digitnya sama dengan parseRupiahInput, sehingga nilai terformat
 * ("12.500") selalu bisa diparse balik menjadi angka bersih (12500).
 */
export function formatRupiahInput(val) {
  // Nilai dari API/DB berupa number (rupiah utuh) → bulatkan. String yang masuk
  // adalah input pengguna yang memakai titik sebagai pemisah ribuan, sehingga
  // seluruh non-digit dibuang. Ini konsisten dengan parseRupiahInput dan mencegah
  // ketikan lanjutan seperti "1.0000" (dari "1.000" + "0") dianggap desimal lalu
  // runtuh kembali menjadi "1" (bug input mentok di 4 digit).
  const raw = typeof val === 'number' ? Math.round(val) : val;
  const digits = String(raw ?? '').replace(/[^0-9]/g, '');
  if (!digits) return '';
  return digits.replace(/^0+(?=\d)/, '').replace(/\B(?=(\d{3})+(?!\d))/g, '.');
}
