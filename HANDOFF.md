# HANDOFF.md — Serambi POS

Ringkasan singkat untuk melanjutkan sesi setelah reset konteks. Workflow global tetap di `../AGENTS.md` (issue-first, `feat/issue-X-...` dari `main`, tag semver), konteks rinci di `docs/` dan memory Serena.

## Posisi terakhir

### Issue #92 — Pecah `web/static/js/app.js` (frontend)
- Tujuan: memindahkan fungsi standalone di atas `createPosApp` ke modul ES terpisah, tanpa mengubah logic, tanpa mengubah urutan load `prototype.html`.
- Peta modul target (6 file, `web/static/js/`, camelCase):
  - `moneyInput.js` → `roundQty`, `parseRupiahInput`, `formatRupiahInput`
  - `escposReceipt.js` → `buildEscPosReceiptBase64`
  - `unitPricing.js` → `STORE_UNITS`, `parseAndValidateUnits`, `resolveUnitPrice`
  - `orderPeriods.js` → `getPeriodBounds`, `filterOrdersByPeriod`
  - `financialSummary.js` → `computeFinancialSummary`
  - `batchFefo.js` → `sortBatchesFefo`, `parseAndValidateBatches`, `deductFromBatchesFefo`, `restoreToBatches`
- Status: **OPEN** (masih berjalan). Permukaan ekspor `app.js` harus tetap identik untuk `tests/js/prototype.test.mjs` (~24 simbol).

### Issue #94 — Refactor `internal/orders` (backend, prioritas 2)
- **Selesai.** PR #95 (`feat/issue-94-refactor-orders-pricing`) siap merge ke `main`.
- `priceAndDeductItems`: 10 parameter → struct `priceAndDeductParams`; return tetap 4 nilai.
- File baru:
  - `internal/orders/pricing_deduct.go` → `resolveSalesUnit`, `deductExpiringStock`, `deductSimpleStock`, `updateProductStockAfterDeduct`.
  - `internal/orders/create_order.go` → `validateCreateOrderRequest`, `lookupIdempotentOrder`, `attachCashShift`, `resolveOrderChannel`.
- `service.go` menyusut 1563 → 1250 baris. `ConfirmPendingOrder` tidak diubah logikanya.
- Invariant dipertahankan: semua `FOR UPDATE`, `tenant_id` hanya dari sesi, urutan lock ascending `product_id`, sort FEFO verbatim, pesan/sentinel error identik.
- Verifikasi: `go build`/`go vet`/`gofmt` (orders) bersih; `go test -race ./internal/orders/... ./internal/httpx/...` hijau.

## Target berikutnya (temuan test gagal)
- `internal/reports/TestReportSummaryCSVAndSettings` **FAIL** dengan error
  `barang belum dicek (Cek Cepat Barang) ... : Susu UHT` (`ErrProductNotAudited`).
- Sumber: gate audit `if !prod.IsAudited` di `lockAndLoadProducts` (`internal/orders/service.go`).
- Status: **pre-existing** (gagal identik di `main` tanpa refactor #94) — bukan akibat refactor backend.
- Dugaan: fitur `is_audited` ditambahkan setelah `reports_test.go` dibuat; test perlu produk yang sudah di-audit (atau update fixture) sebelum bisa hijau.

## Catatan operasional
- `HANDOFF.md` ini dibuat setelah sesi Issue #92 & #94; perbarui setiap kali 1 fitur/bug selesai agar sesi bisa di-reset.
- Dev DB: `docker compose -f docker-compose.dev.yml up -d` → `DATABASE_URL=postgres://serambi:serambi_dev@127.0.0.1:5432/serambi_pos?sslmode=disable`.
- `gofmt -l .` menandai 2 file pre-existing belum diformat: `internal/catalog/service.go`, `internal/config/config.go` (di luar scope, belum disentuh — kandidat cleanup).