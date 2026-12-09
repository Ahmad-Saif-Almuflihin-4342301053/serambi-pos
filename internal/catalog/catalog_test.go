package catalog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/auth"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/catalog"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/db"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
)

func openCatalogTestEnv(t *testing.T) (*pgxpool.Pool, *auth.Service, *catalog.Service) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping PostgreSQL catalog integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := db.RunMigrations(ctx, dsn); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	pool, err := db.NewPool(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(pool.Close)

	store, err := storage.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	return pool, auth.NewService(pool, 14), catalog.NewService(pool, store)
}

func TestCatalogTenantIsolationAndStaffHppRedaction(t *testing.T) {
	_, authSvc, catSvc := openCatalogTestEnv(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()

	tokoA, err := authSvc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Katalog A",
		FullName:  "Owner A",
		Email:     fmt.Sprintf("cat-a-%d@serambi.test", suffix),
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("register A: %v", err)
	}
	tokoB, err := authSvc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Katalog B",
		FullName:  "Owner B",
		Email:     fmt.Sprintf("cat-b-%d@serambi.test", suffix),
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("register B: %v", err)
	}

	created, err := catSvc.CreateProduct(ctx, tokoA.Principal.TenantID, tokoA.Principal.UserID, catalog.SaveProductInput{
		Name:        "Kopi Sachet Susu",
		Rack:        "ETALASE A1",
		CostPrice:   1150,
		TrackExpiry: true,
		Batches: []catalog.BatchInput{
			{Code: "KP-01", ExpiryDate: "2027-03-01", RemainingQty: 80, UnitCost: 1150, Notes: "Batch awal"},
		},
		Units: []catalog.UnitPayload{
			{Unit: "PCS", Conversion: 1, RetailPrice: 1500},
			{Unit: "RENTENG", Conversion: 10, RetailPrice: 14500},
		},
	})
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	// Tenant B must not see or mutate Tenant A's product
	listB, _, err := catSvc.ListProducts(ctx, tokoB.Principal.TenantID, "OWNER")
	if err != nil {
		t.Fatalf("ListProducts B: %v", err)
	}
	if len(listB) != 0 {
		t.Fatalf("expected Tenant B catalog empty, got %d items", len(listB))
	}

	prodUUID, _ := db.ParseUUID(created.ID)
	if _, err := catSvc.StockIn(ctx, tokoB.Principal.TenantID, tokoB.Principal.UserID, prodUUID, catalog.StockInInput{
		UnitName: "PCS", Qty: 10, UnitBuyPrice: 1200,
	}); !errors.Is(err, catalog.ErrProductNotFound) {
		t.Fatalf("expected ErrProductNotFound cross-tenant StockIn, got %v", err)
	}

	// STAFF JSON must contain zero HPP fields (cost_price, unit_cost)
	staffItems, etagStaff, err := catSvc.ListProducts(ctx, tokoA.Principal.TenantID, "STAFF")
	if err != nil || etagStaff == "" {
		t.Fatalf("ListProducts STAFF failed: err=%v etag=%q", err, etagStaff)
	}
	staffJSON, _ := json.Marshal(staffItems)
	if strings.Contains(string(staffJSON), "cost_price") || strings.Contains(string(staffJSON), "unit_cost") {
		t.Fatalf("STAFF catalog JSON leaked HPP: %s", string(staffJSON))
	}

	// OWNER JSON includes cost_price and unit_cost
	ownerItems, _, err := catSvc.ListProducts(ctx, tokoA.Principal.TenantID, "OWNER")
	if err != nil {
		t.Fatalf("ListProducts OWNER failed: %v", err)
	}
	ownerJSON, _ := json.Marshal(ownerItems)
	if !strings.Contains(string(ownerJSON), "cost_price") || !strings.Contains(string(ownerJSON), "unit_cost") {
		t.Fatalf("OWNER catalog JSON missing HPP fields: %s", string(ownerJSON))
	}
}

func TestStockInAndWriteOffAtomic(t *testing.T) {
	_, authSvc, catSvc := openCatalogTestEnv(t)
	ctx := context.Background()

	owner, err := authSvc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Stok Batch",
		FullName:  "Owner Stok",
		Email:     fmt.Sprintf("stok-%d@serambi.test", time.Now().UnixNano()),
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	prod, err := catSvc.CreateProduct(ctx, owner.Principal.TenantID, owner.Principal.UserID, catalog.SaveProductInput{
		Name:        "Cup Puding 120ml",
		Rack:        "RAK A1",
		CostPrice:   260,
		TrackExpiry: true,
		Batches: []catalog.BatchInput{
			{Code: "CUP-01", ExpiryDate: "2027-01-15", RemainingQty: 100, UnitCost: 260},
		},
		Units: []catalog.UnitPayload{
			{Unit: "PCS", Conversion: 1, RetailPrice: 400},
			{Unit: "SLOP", Conversion: 50, RetailPrice: 16500},
		},
	})
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	prodUUID, _ := db.ParseUUID(prod.ID)

	// StockIn 2 SLOP (= 100 PCS) at Rp 15.000/SLOP (= Rp 300/PCS) and new sell price Rp 450/PCS
	afterIn, err := catSvc.StockIn(ctx, owner.Principal.TenantID, owner.Principal.UserID, prodUUID, catalog.StockInInput{
		UnitName:     "SLOP",
		Qty:          2,
		UnitBuyPrice: 15000,
		SellPrice:    450,
		ExpiryDate:   "2027-06-01",
		Notes:        "Kulakan baru",
	})
	if err != nil {
		t.Fatalf("StockIn: %v", err)
	}
	if afterIn.Stock != 200 || afterIn.CostPrice != 300 {
		t.Fatalf("expected stock=200 cost=300 after 2 SLOP in, got stock=%.2f cost=%.2f", afterIn.Stock, afterIn.CostPrice)
	}

	// WriteOff EXPIRED_DAMAGED of 20 PCS from CUP-01 (unitCost=260 -> loss=5200)
	woDmg, err := catSvc.WriteOff(ctx, owner.Principal.TenantID, owner.Principal.UserID, prodUUID, catalog.WriteOffInput{
		BatchCode: "CUP-01",
		Qty:       20,
		Type:      "EXPIRED_DAMAGED",
		Reason:    "Rusak kena air hujan",
	})
	if err != nil {
		t.Fatalf("WriteOff EXPIRED_DAMAGED: %v", err)
	}
	if woDmg.LossAmount != 5200 || woDmg.NewStock != 180 {
		t.Fatalf("unexpected damaged write-off result: %+v", woDmg)
	}

	// WriteOff RETURN_SUPPLIER of 30 PCS -> loss=0, stock=150
	woRet, err := catSvc.WriteOff(ctx, owner.Principal.TenantID, owner.Principal.UserID, prodUUID, catalog.WriteOffInput{
		BatchCode: "CUP-01",
		Qty:       30,
		Type:      "RETURN_SUPPLIER",
		Reason:    "Tukar guling supplier",
	})
	if err != nil {
		t.Fatalf("WriteOff RETURN_SUPPLIER: %v", err)
	}
	if woRet.LossAmount != 0 || woRet.NewStock != 150 {
		t.Fatalf("unexpected return write-off result: %+v", woRet)
	}
}

// --- Tahap 1 (#3): mode shadow normalisasi katalog ---

func strPtr(s string) *string { return &s }

// captureShadowLogs mengganti slog default dengan handler ke buffer agar
// warning shadow bisa diverifikasi; default logger dikembalikan saat cleanup.
func captureShadowLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestCatalogShadowModeReportsDriftWithoutBlocking(t *testing.T) {
	_, authSvc, catSvc := openCatalogTestEnv(t)
	ctx := context.Background()
	owner, err := authSvc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Shadow",
		FullName:  "Owner Shadow",
		Email:     fmt.Sprintf("shadow-%d@serambi.test", time.Now().UnixNano()),
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	// Mode default (off) tidak boleh menulis satu pun log shadow.
	t.Setenv("CATALOG_STRANGLE_MODE", "")
	logs := captureShadowLogs(t)
	if _, err := catSvc.CreateProduct(ctx, owner.Principal.TenantID, owner.Principal.UserID, catalog.SaveProductInput{
		Name:      "Teh  Botol   Kris",
		CostPrice: 3000,
		Units:     []catalog.UnitPayload{{Unit: "PCS", Conversion: 1, RetailPrice: 5000}},
	}); err != nil {
		t.Fatalf("CreateProduct off-mode: %v", err)
	}
	if logs.Len() != 0 {
		t.Fatalf("mode off tidak boleh menulis log shadow: %s", logs.String())
	}

	// Mode shadow melaporkan drift, tetapi data yang tersimpan dan kontrak
	// JSON tidak berubah (zero-domino).
	t.Setenv("CATALOG_STRANGLE_MODE", "shadow")
	logs.Reset()
	in := catalog.SaveProductInput{
		Name:      "Kopi  Sachet   Susu",
		SKU:       "KP 001",
		CostPrice: 1150.123456,
		Units: []catalog.UnitPayload{{
			Unit: "PCS", Conversion: 1, RetailPrice: 1500, Barcode: strPtr("8998 8998"),
		}},
		Batches: []catalog.BatchInput{{
			Code: "KP 01", ExpiryDate: "2027-03-01", RemainingQty: 10, UnitCost: 1150.123456,
		}},
	}
	created, err := catSvc.CreateProduct(ctx, owner.Principal.TenantID, owner.Principal.UserID, in)
	if err != nil {
		t.Fatalf("CreateProduct shadow-mode tidak boleh memblokir data bermasalah: %v", err)
	}
	// Perilaku lama dipertahankan: hanya TrimSpace, tanpa normalisasi whitespace baru.
	if created.Name != strings.TrimSpace(in.Name) {
		t.Fatalf("shadow mode tidak boleh menormalkan name: got %q want %q", created.Name, strings.TrimSpace(in.Name))
	}
	out := logs.String()
	for _, want := range []string{"normalisasi whitespace", "spasi/tanda hubung", "pembulatan 4 desimal"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected shadow log containing %q, got: %s", want, out)
		}
	}
	// Kontrak JSON view tidak boleh bertambah field diagnostik shadow.
	raw, err := json.Marshal(created)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var view map[string]any
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, forbidden := range []string{"warnings", "findings", "shadow"} {
		if _, ok := view[forbidden]; ok {
			t.Fatalf("shadow mode menambah field %q pada kontrak JSON: %s", forbidden, raw)
		}
	}
}

func TestCatalogShadowDuplicateNameIsTenantScoped(t *testing.T) {
	_, authSvc, catSvc := openCatalogTestEnv(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	tokoA, err := authSvc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Dup A",
		FullName:  "Owner Dup A",
		Email:     fmt.Sprintf("dup-a-%d@serambi.test", suffix),
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("register A: %v", err)
	}
	tokoB, err := authSvc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Dup B",
		FullName:  "Owner Dup B",
		Email:     fmt.Sprintf("dup-b-%d@serambi.test", suffix),
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("register B: %v", err)
	}

	t.Setenv("CATALOG_STRANGLE_MODE", "shadow")
	logs := captureShadowLogs(t)

	units := []catalog.UnitPayload{{Unit: "PCS", Conversion: 1, RetailPrice: 1500}}
	prodA, err := catSvc.CreateProduct(ctx, tokoA.Principal.TenantID, tokoA.Principal.UserID, catalog.SaveProductInput{
		Name:  "Kopi Sachet Susu",
		Units: units,
	})
	if err != nil {
		t.Fatalf("CreateProduct A: %v", err)
	}

	// Nama sama di tenant B tidak boleh memicu peringatan duplikat dari data
	// tenant A (isolasi tenant_id pada pemeriksaan shadow).
	if _, err := catSvc.CreateProduct(ctx, tokoB.Principal.TenantID, tokoB.Principal.UserID, catalog.SaveProductInput{
		Name:  "KOPI  SACHET SUSU",
		Units: units,
	}); err != nil {
		t.Fatalf("CreateProduct B: %v", err)
	}
	if strings.Contains(logs.String(), "sama dengan produk") {
		t.Fatalf("peringatan duplikat nama bocor antar tenant: %s", logs.String())
	}

	// Update produk A dengan nama yang sama tidak boleh dianggap duplikat dirinya.
	prodAUUID, _ := db.ParseUUID(prodA.ID)
	logs.Reset()
	if _, err := catSvc.UpdateProduct(ctx, tokoA.Principal.TenantID, prodAUUID, catalog.SaveProductInput{
		Name:  "Kopi Sachet Susu",
		Units: units,
	}); err != nil {
		t.Fatalf("UpdateProduct A: %v", err)
	}
	if strings.Contains(logs.String(), "sama dengan produk") {
		t.Fatalf("produk tidak boleh dianggap duplikat dirinya sendiri: %s", logs.String())
	}

	// Barang kedua di tenant A dengan nama serupa harus terdeteksi.
	logs.Reset()
	if _, err := catSvc.CreateProduct(ctx, tokoA.Principal.TenantID, tokoA.Principal.UserID, catalog.SaveProductInput{
		Name:  "Kopi  Sachet Susu",
		Units: units,
	}); err != nil {
		t.Fatalf("CreateProduct A kedua: %v", err)
	}
	if !strings.Contains(logs.String(), "sama dengan produk") || !strings.Contains(logs.String(), "Kopi Sachet Susu") {
		t.Fatalf("expected warning duplikat nama dalam tenant A, got: %s", logs.String())
	}
}

func TestStockInShadowModeReportsDriftWithoutBlocking(t *testing.T) {
	_, authSvc, catSvc := openCatalogTestEnv(t)
	ctx := context.Background()
	owner, err := authSvc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Shadow Stok",
		FullName:  "Owner Shadow Stok",
		Email:     fmt.Sprintf("shadow-stok-%d@serambi.test", time.Now().UnixNano()),
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	prod, err := catSvc.CreateProduct(ctx, owner.Principal.TenantID, owner.Principal.UserID, catalog.SaveProductInput{
		Name:        "Kopi Sachet Susu",
		TrackExpiry: true,
		Batches: []catalog.BatchInput{
			{Code: "KP-01", ExpiryDate: "2027-03-01", RemainingQty: 80, UnitCost: 1150},
		},
		Units: []catalog.UnitPayload{{Unit: "PCS", Conversion: 1, RetailPrice: 1500}},
	})
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	prodUUID, _ := db.ParseUUID(prod.ID)

	t.Setenv("CATALOG_STRANGLE_MODE", "shadow")
	logs := captureShadowLogs(t)

	// Tanggal non-ISO (iPOS DD/MM/YYYY) tetap ditolak sesuai perilaku lama,
	// tetapi drift-nya tercatat sebagai warning shadow.
	_, err = catSvc.StockIn(ctx, owner.Principal.TenantID, owner.Principal.UserID, prodUUID, catalog.StockInInput{
		UnitName:   "PCS",
		Qty:        10,
		ExpiryDate: "01/03/2027",
	})
	if err == nil {
		t.Fatal("expiry_date non-ISO harus tetap ditolak (perilaku lama dipertahankan)")
	}
	if !strings.Contains(logs.String(), "non-ISO") {
		t.Fatalf("expected warning expiry_date non-ISO, got: %s", logs.String())
	}

	// Kuantitas yang akan dibulatkan dilaporkan tanpa memblokir stok masuk.
	logs.Reset()
	after, err := catSvc.StockIn(ctx, owner.Principal.TenantID, owner.Principal.UserID, prodUUID, catalog.StockInInput{
		UnitName:     "PCS",
		Qty:          1.23456,
		UnitBuyPrice: 1200,
		ExpiryDate:   "2027-06-01",
		Notes:        "Kulakan baru",
	})
	if err != nil {
		t.Fatalf("StockIn shadow-mode tidak boleh memblokir: %v", err)
	}
	if !strings.Contains(logs.String(), "dibulatkan") {
		t.Fatalf("expected warning pembulatan qty, got: %s", logs.String())
	}
	if math.Abs(after.Stock-81.235) > 0.0005 {
		t.Fatalf("expected stok 81.235 (pembulatan lama dipertahankan), got %.3f", after.Stock)
	}
}
