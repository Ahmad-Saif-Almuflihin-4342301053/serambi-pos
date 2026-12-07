package customers_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/auth"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/catalog"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/customers"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/db"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/storage"
)

func TestCustomerCustomPricesAndTenantIsolation(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping PostgreSQL customer integration test")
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
	defer pool.Close()

	store, _ := storage.NewLocalStore(t.TempDir())
	authSvc := auth.NewService(pool, 14)
	catSvc := catalog.NewService(pool, store)
	custSvc := customers.NewService(pool)

	suffix := time.Now().UnixNano()
	tokoA, err := authSvc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Pelanggan A",
		FullName:  "Owner A",
		Email:     fmt.Sprintf("cust-a-%d@serambi.test", suffix),
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("register A: %v", err)
	}
	tokoB, err := authSvc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Pelanggan B",
		FullName:  "Owner B",
		Email:     fmt.Sprintf("cust-b-%d@serambi.test", suffix),
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("register B: %v", err)
	}

	// ListCustomers seeds "Pembeli Umum" automatically
	listA, err := custSvc.ListCustomers(ctx, tokoA.Principal.TenantID)
	if err != nil || len(listA) != 1 || !listA[0].IsDefault {
		t.Fatalf("expected seeded Pembeli Umum, got %+v err=%v", listA, err)
	}

	prod, err := catSvc.CreateProduct(ctx, tokoA.Principal.TenantID, tokoA.Principal.UserID, catalog.SaveProductInput{
		Name:      "Mika Kue 2C",
		CostPrice: 36500,
		Units:     []catalog.UnitPayload{{Unit: "PAK", Conversion: 1, RetailPrice: 42000}},
	})
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}

	sppg, err := custSvc.CreateCustomer(ctx, tokoA.Principal.TenantID, customers.CreateCustomerInput{
		Name:        "SPPG Dapur Sehat",
		PhoneWA:     "6281200007777",
		DefaultTier: "CUSTOM",
	})
	if err != nil {
		t.Fatalf("CreateCustomer: %v", err)
	}

	key := prod.ID + ":PAK"
	sppgUUID, _ := db.ParseUUID(sppg.ID)
	updated, err := custSvc.UpdateCustomer(ctx, tokoA.Principal.TenantID, sppgUUID, customers.UpdateCustomerInput{
		Name:           "SPPG Dapur Sehat",
		PhoneWA:        "6281200007777",
		DefaultTier:    "CUSTOM",
		PriceMarkupPct: 10,
		CustomPrices:   map[string]int64{key: 44500},
	})
	if err != nil {
		t.Fatalf("UpdateCustomer: %v", err)
	}
	if updated.PriceMarkupPct != 10 || updated.CustomPrices[key] != 44500 {
		t.Fatalf("custom prices not persisted: %+v", updated)
	}

	// Tenant B cannot update Tenant A's customer
	if _, err := custSvc.UpdateCustomer(ctx, tokoB.Principal.TenantID, sppgUUID, customers.UpdateCustomerInput{
		Name: "Hijack",
	}); !errors.Is(err, customers.ErrCustomerNotFound) {
		t.Fatalf("expected ErrCustomerNotFound cross-tenant UpdateCustomer, got %v", err)
	}
}
