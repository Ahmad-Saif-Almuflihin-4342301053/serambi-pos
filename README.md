# serambi-pos

Open-source lightweight mobile-first POS for SMEs & wholesale/retail shops — built with **Go + Alpine.js + Tailwind CSS + PostgreSQL**, optimized to run smoothly on low-end Android phones and local Windows 10 / Linux servers.

## Status Saat Ini: Prototipe Interaktif (Issue #6)

Prototipe interaktif 4 layar mobile-first sudah dapat dijalankan langsung secara statis tanpa database terlebih dahulu:

1. **Kasir 3-Ketuk:** Input *Smart Quick-Type* (`2 dus cup`, `3 renceng kopi`, `0.5 kg gula`), segmented toggle satuan tanpa dropdown, **QRIS Dinamis EMVCo** (Tag `54` + CRC16-CCITT), dan **Kirim ke Kasir** (*Pick-to-Cashier*).
2. **Antrean Kasir & Daftar Order:** Tampilan hitungan fisik besar (`3 Macam · Total 10 Item`) untuk cek sekilas 3 detik, verifikasi transfer/QRIS Owner, cicilan piutang, & audit Void wajib alasan.
3. **Cek Stok, Lokasi Rak & Shift Laci:** Filter rak fisik, Stok Masuk 10 detik (Owner), Kas Keluar wajib foto bukti terkompresi **WebP** di browser, *Cash Drop Alert*, dan **Tutup Kas Blind Count**.
4. **Dashboard 6 Laporan Prioritas Owner:** Pending, Belum Bayar, Audit Void + jam CCTV, Fast-Moving, Slow-Moving, Expiry Bucket + **Spot-Check 5 Barang Rawan** + **Timeline CCTV**.

## Cara Menjalankan Prototipe & Test

```bash
# 1. Jalankan unit test parser & QRIS EMVCo (Node 20+)
node --test tests/js/prototype.test.mjs

# 2. Jalankan static web server lokal dan buka di browser / HP
python3 -m http.server 8080 --directory web
# Buka http://localhost:8080/prototype.html
```

## Lisensi

[MIT License](./LICENSE)
