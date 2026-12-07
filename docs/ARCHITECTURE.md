# Desain Arsitektur Backend — Serambi POS (Go + PostgreSQL)

> Status: **Disetujui (Locked)** · Referensi utama Sprint 1 (#44) dan Sprint 2–6.

## 1. Temuan Penting Sebelum Mulai

| # | Temuan | Dampak | Keputusan |
| :- | :--- | :--- | :--- |
| 1 | Issue **#1–#5** (MVP self-host 1 toko, ID `BIGSERIAL`, uang `NUMERIC(14,2)`) bertabrakan dengan Issue **#44** (SaaS multi-tenant, `tenant_id UUID`, Heroku). | Kalau dikerjakan sesuai urutan lama, skema harus dirombak ulang saat masuk SaaS. | Satukan jadi **1 roadmap baru**: skema multi-tenant sejak awal; mode self-host = 1 tenant default (`SAAS_MODE=false`). |
| 2 | `.gitignore` memblokir **`*.sql`** (untuk mencegah dump data toko). | File migrasi `migrations/*.sql` tidak akan ikut ter-commit. | Tambah pengecualian `!migrations/*.sql` dan `!internal/db/queries/*.sql` (dump tetap terblokir). |
| 3 | Printer thermal Bluetooth (`/dev/rfcomm0`) saat ini dijembatani `scripts/serve_pos.py` lokal. | Server di **Heroku tidak bisa menjangkau Bluetooth di toko** — bridge Bluetooth tidak dijalankan di Heroku. | Print agent kecil tetap jalan **di PC kasir** + RawBT/`window.print()` di HP Android (lihat §8). |
| 4 | Mesin dev awal belum punya `go`, `psql`, `sqlc`, maupun `heroku` CLI. | Sprint 0 menyiapkan scaffolding config & CI terlebih dahulu. | Postgres dev via Docker Compose; Go & `sqlc` diinstal sebelum Sprint 1. |
| 5 | Prototipe sudah punya fitur tambahan: harga jual kustom per batch, alert harga, write-off batch, harga khusus per pelanggan per satuan, DP/cicilan. | Skema lama kurang tabel. | Sudah dimasukkan ke model data §5. |

---

## 2. Prinsip Arsitektur

1. **Modular monolith, 1 binary.** Satu `serambi-pos` binary (API + UI ter-embed). Tidak ada microservice — cocok untuk toko UMKM dan Heroku Basic (512 MB RAM).
2. **Server adalah sumber kebenaran harga, stok, dan uang.** Browser hanya menampilkan; harga final, potong stok FEFO, HPP, dan QRIS dinamis dihitung ulang di server.
3. **UI prototipe dipakai ulang, bukan ditulis ulang.** `prototype.html` + Alpine.js tetap jadi UI produksi; yang diganti hanya lapisan data (`localStorage` -> API).
4. **Multi-tenant sejak baris pertama.** Semua tabel bisnis wajib punya `tenant_id`; `tenant_id` hanya diambil dari sesi login, tidak pernah dari body/URL.
5. **Ponytail.** Dependensi runtime Go hanya 4: `chi`, `pgx/v5`, `goose`, `x/crypto`. Logging pakai `log/slog`, config pakai env stdlib.

---

## 3. Gambaran Sistem

```mermaid
flowchart LR
    subgraph Toko["Toko (HP Android dan PC Kasir)"]
        B["Browser: prototype.html + Alpine.js"]
        PA["Print Agent lokal (opsional, PC kasir)"]
        PR["Printer Thermal Bluetooth"]
        B -- "fetch http://127.0.0.1" --> PA --> PR
        B -. "fallback: RawBT / window.print" .-> PR
    end

    subgraph Cloud["Heroku (SaaS) atau PC Server Toko (self-host)"]
        API["serambi-pos binary (chi router)"]
        W["Worker goroutine: Telegram dan scheduler"]
        API --- W
    end

    DB[("PostgreSQL")]
    S3[("Media WebP: Cloudflare R2 atau folder lokal")]
    TG["Telegram Bot API"]

    B -- "HTTPS JSON /api/v1 + cookie sesi" --> API
    API --> DB
    API --> S3
    W --> TG
```

---

## 4. Keputusan Stack

| Area | Pilihan | Alasan singkat |
| :--- | :--- | :--- |
| Bahasa | Go 1.24+ | 1 binary, ~20–40 MB RAM, cocok Heroku Basic & PC toko. |
| Router | `go-chi/chi/v5` | Kompatibel `net/http` standar, middleware ringan. |
| DB driver | `jackc/pgx/v5` + `pgxpool` | Driver Postgres tercepat, dukungan `FOR UPDATE`, tx, `COPY`. |
| Query | **`sqlc`** (codegen saat dev, bukan dependency runtime) | SQL ditulis manual tapi type-safe; mudah memastikan setiap query memuat `tenant_id`. |
| Migrasi | `pressly/goose/v3` + `embed` | Dijalankan via **Heroku release phase** (`bin/serambi-pos migrate`), bukan saat startup. |
| Password | Argon2id (`x/crypto/argon2`) | Standar OWASP. |
| Sesi | **Tabel `sessions` + cookie token acak** (`HttpOnly; Secure; SameSite=Lax`) | Sesi DB bisa **dicabut seketika** saat karyawan resign/HP hilang. |
| Uang | `BIGINT` rupiah utuh | Rupiah tanpa sen; frontend sudah memakai integer (`Math.round`). HPP satuan dasar `NUMERIC(14,4)`, dibulatkan di level baris. |
| Kuantitas | `NUMERIC(12,3)` | Mendukung `85.5 KG` gula curah. |
| Waktu | `TIMESTAMPTZ`, laporan di zona `Asia/Jakarta` | Konsisten dengan filter periode di prototipe. |
| Realtime antrean | **Polling 5 detik + `ETag`/`304`** | Sederhana & aman terhadap timeout router Heroku. |
| Media | Interface `Storage`: `R2Storage` (SaaS) / `LocalStorage` (self-host) | Filesystem Heroku hilang tiap restart; DB hanya simpan path. |
| Test | `go test -race` + Postgres 16 asli di GitHub Actions (service container) | Uji concurrency & `FOR UPDATE` memakai Postgres sungguhan. |

---

## 5. Model Data (dipetakan dari mock prototipe)

**Platform (2):** `tenants`, `tenant_counters` (nomor nota per toko, via `UPDATE ... RETURNING`).
**Akses (3):** `users`, `sessions`, `app_settings` (1 baris/tenant: nama toko, QRIS statis, batas tunai Rp 500 rb, batas cash-drop, kebijakan akses staf, flag fitur).
**Katalog & Stok (5):** `products`, `product_units`, `product_batches`, `stock_movements` (ledger semua mutasi termasuk write-off), `price_alerts`.
**Pelanggan (2):** `customers`, `customer_prices` (harga khusus per pelanggan x satuan).
**Transaksi (4):** `orders`, `order_items`, `order_item_batches` (alokasi FEFO per batch -> untuk void presisi & rincian batch Owner), `order_payments` (DP, cicilan, approval).
**Laci (2):** `cash_shifts`, `cash_movements` (kas keluar + `proof_key` foto WebP).
**Audit (1):** `activity_logs`.

> Tabel billing SaaS (`subscription_invoices`, `webhook_events`, `tenant_usage_monthly`) **ditunda ke Sprint 6** (YAGNI sampai ada toko kedua yang bayar).

```mermaid
erDiagram
    tenants ||--o{ users : "punya"
    tenants ||--|| app_settings : "punya"
    tenants ||--o{ products : "punya"
    products ||--o{ product_units : "dijual dalam"
    products ||--o{ product_batches : "stok per batch"
    products ||--o{ stock_movements : "ledger"
    tenants ||--o{ customers : "punya"
    customers ||--o{ customer_prices : "harga khusus"
    product_units ||--o{ customer_prices : "untuk satuan"
    customers ||--o{ orders : "membeli"
    orders ||--o{ order_items : "berisi"
    order_items ||--o{ order_item_batches : "diambil dari"
    product_batches ||--o{ order_item_batches : "dialokasikan"
    orders ||--o{ order_payments : "dibayar via"
    cash_shifts ||--o{ order_payments : "tunai masuk"
    cash_shifts ||--o{ cash_movements : "kas keluar"
    users ||--o{ sessions : "login"
```

**Aturan skema wajib:**
- Setiap tabel bisnis: `tenant_id UUID NOT NULL REFERENCES tenants(id)` + index komposit diawali `tenant_id`.
- `UNIQUE (tenant_id, sku)`, `UNIQUE (tenant_id, idempotency_key)` di `orders`, `UNIQUE (tenant_id, order_number)`.
- Tidak ada `DELETE` untuk `orders`; pembatalan = status `VOIDED` + alasan >= 10 karakter.
- Status order mengikuti prototipe: `PENDING`, `WAITING_APPROVAL`, `UNPAID`, `PAID`, `VOIDED`.

---

## 6. Alur Kritis: Checkout Atomik

```mermaid
sequenceDiagram
    participant UI as Browser Kasir
    participant API as Go API
    participant DB as PostgreSQL
    UI->>API: POST /api/v1/orders (Idempotency-Key, items, pay_method)
    API->>DB: BEGIN
    API->>DB: Cek idempotency_key (jika ada, kembalikan order lama)
    API->>DB: SELECT products ... ORDER BY id FOR UPDATE
    API->>API: Hitung harga resmi (custom / grosir / ecer) dan aturan Hybrid Approval
    API->>DB: Alokasi batch FEFO (lewati expired), tulis order_item_batches
    API->>DB: Tulis orders, order_items, order_payments, stock_movements
    API->>DB: Update cash_shifts.expected_cash (tunai, shift OPEN)
    API->>DB: COMMIT
    API-->>UI: 201 order + receipt
    API--)API: Kirim alert Telegram via worker (asinkron)
```

- **Kunci berurutan `ORDER BY id`** mencegah deadlock antar 2 HP kasir.
- **STAFF tidak bisa** mengirim harga manual/diskon (`403`). DTO `STAFF` secara compile-time tidak punya field `cost_price`/`total_hpp`.
- Uji wajib: 2 goroutine checkout stok terakhir bersamaan -> tepat 1 sukses, 1 dapat `409`.

---

## 7. Struktur Folder Target (Sprint 1–6)

```text
serambi-pos/
├─ cmd/serambi-pos/main.go        # subcommand: serve | migrate | seed-demo
├─ internal/
│  ├─ config/                     # env -> struct
│  ├─ db/                         # pgxpool + sqlc generated (queries/*.sql -> sqlc/)
│  ├─ httpx/                      # router, middleware (auth, tenant, role, staff-access, request-id)
│  ├─ auth/                       # argon2id, sessions
│  ├─ catalog/                    # produk, satuan, batch, stok masuk, write-off, alert harga
│  ├─ customers/                  # pelanggan + harga khusus
│  ├─ orders/                     # checkout, approval, void, pembayaran/cicilan, QRIS
│  ├─ shifts/                     # laci kas, kas keluar, blind count
│  ├─ reports/                    # agregasi SQL laporan + CSV
│  ├─ notify/                     # Telegram worker + scheduler 07:00 / 20:30 WIB
│  ├─ storage/                    # R2 / lokal
│  └─ qris/                       # port qrisEmvco.js (test vector CRC16 yang sama)
├─ migrations/                    # 00001_*.sql (di-whitelist di .gitignore)
├─ web/                           # UI existing, di-embed via //go:embed
├─ tools/print-agent/             # binary kecil pengganti serve_pos.py (opsional, Sprint 4)
├─ Procfile                       # release: bin/serambi-pos migrate · web: bin/serambi-pos serve
├─ sqlc.yaml                      # konfigurasi codegen sqlc
└─ docker-compose.dev.yml         # Postgres 16 untuk dev lokal
```

---

## 8. Integrasi Frontend & Printer

**Frontend (zero rewrite, demo tetap hidup):**
- Tambah `web/static/js/api.js` berisi fungsi dengan bentuk data yang **sama persis** dengan objek mock saat ini (`products`, `orders`, `shift`, dst.).
- Feature flag `DATA_SOURCE`: `demo` (`localStorage` — tetap dipakai GitHub Pages & unit test JS) atau `api` (server Go).
- Migrasi per domain mengikuti sprint (Barang -> Kasir -> Laci -> Laporan), tidak big-bang.
- Katalog di-cache di browser (`ETag`) agar Quick-Type parser tetap instan di HP kentang; draft keranjang tetap di `localStorage`.

**Printer thermal Bluetooth (tidak bisa lewat Heroku):**
1. **PC kasir:** `print-agent` Go kecil (~10 MB RAM) di `127.0.0.1`, port dari `serve_pos.py`, CORS hanya untuk origin toko.
2. **HP Android:** kirim struk ke aplikasi **RawBT** (intent) atau `window.print()` 58/80 mm — fallback sudah tersedia di prototipe.

---

## 9. Keamanan Multi-Tenant

- `TenantMiddleware` menaruh `tenant_id`, `user_id`, `role` dari sesi DB ke `context`; semua query `sqlc` wajib parameter `tenant_id`.
- Test anti-IDOR: user toko A akses ID milik toko B -> `404`.
- CSRF: cookie `SameSite=Lax` + cek header `Origin` pada semua `POST`/`PATCH`/`DELETE`.
- Rate limit login per IP+email (in-memory, 1 dyno cukup).
- `StaffAccessMiddleware` (`OFF` / `WIFI_ONLY` via IP publik dari `X-Forwarded-For` / `GPS_RADIUS`); `OWNER` selalu bypass.
- Postgres **RLS ditunda**; fase awal cukup filter aplikasi + test isolasi.

---

## 10. Deployment

| Mode | Lingkungan | Catatan |
| :--- | :--- | :--- |
| **SaaS** (`SAAS_MODE=true`) | Heroku Basic dyno + Heroku Postgres Essential + Cloudflare R2 | Migrasi di release phase; 1 dyno -> scheduler in-process aman. Pool DB kecil (`MaxConns` <= 10). |
| **Staging** | App Heroku terpisah, dideploy dari tag `vX.Y.Z-SNAPSHOT.N` | Sesuai aturan tag di `AGENTS.md`. |
| **Self-host** (`SAAS_MODE=false`) | PC toko Windows/Linux + Postgres lokal, `STORAGE_DRIVER=local` | Binary yang sama; 1 tenant default otomatis dibuat. |

---

## 11. Roadmap Sprint

| Sprint | Isi | Issue |
| :- | :--- | :--- |
| **0** | Dokumen `docs/ARCHITECTURE.md`, whitelist `.gitignore`, `docker-compose.dev.yml`, `.env.example`, `Procfile`, `sqlc.yaml`, CI (`go test` + `node --test`), penataan issue | **#57** |
| **1** | Toolchain Go + skema inti multi-tenant + `tenants`/`users`/`sessions`/`app_settings`, auth (`register`/`login`/`logout`/`me`), `/healthz`, embed UI, deploy staging Heroku | **#44** |
| **2** | API Katalog, satuan, batch, stok masuk, write-off, pelanggan & harga khusus -> wiring tab **Barang** & **Pelanggan** | #2 (terintegrasi) |
| **3** | Mesin order, Hybrid Approval, QRIS server-side, antrean pending (polling) -> wiring **Kasir** & **Transaksi** | #3 (terintegrasi) |
| **4** | Laci kas blind count, kas keluar + upload WebP, cicilan, void, Telegram, nota WA, print-agent | #4 + #10 (terintegrasi) |
| **5** | Laporan (agregasi SQL, periode, CSV) -> wiring **Laporan** | #5 (terintegrasi) |
| **6** | Billing SaaS (payment gateway, trial -> aktif -> grace -> read-only), FUP, superadmin | Issue baru |

---

## 12. Keputusan Terkunci

1. **Target deploy pertama:** **SaaS di Heroku (`SAAS_MODE=true`, multi-tenant sejak awal)**.
2. **Strategi printer thermal Bluetooth:** **Print Agent lokal di PC kasir (`127.0.0.1`) + RawBT / `window.print()` di HP Android**.
3. **Penataan Issue GitHub:** **#44 direvisi** sesuai arsitektur ini; **#1–#5 & #10 diberi komentar *superseded*/terintegrasi** dan ditautkan ke `docs/ARCHITECTURE.md`.
