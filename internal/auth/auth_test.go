package auth_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/auth"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPasswordHashVerify(t *testing.T) {
	hash, err := auth.HashPassword("rahasia-toko-123")
	if err != nil {
		t.Fatalf("HashPassword error: %v", err)
	}
	ok, err := auth.VerifyPassword("rahasia-toko-123", hash)
	if err != nil || !ok {
		t.Fatalf("expected valid password verification, ok=%v err=%v", ok, err)
	}
	bad, err := auth.VerifyPassword("password-salah", hash)
	if err != nil || bad {
		t.Fatalf("expected mismatch to fail, ok=%v err=%v", bad, err)
	}
	if _, err := auth.VerifyPassword("any", "not-a-valid-hash"); !errors.Is(err, auth.ErrInvalidHash) {
		t.Fatalf("expected ErrInvalidHash, got %v", err)
	}
}

func TestSubscriptionStatusResolver(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

	if got := auth.ResolveSubscriptionStatus("TRIAL", now.Add(48*time.Hour), nil, now); got != "TRIAL" {
		t.Fatalf("expected TRIAL, got %s", got)
	}
	if got := auth.ResolveSubscriptionStatus("TRIAL", now.Add(-24*time.Hour), nil, now); got != "GRACE" {
		t.Fatalf("expected GRACE within 3 days, got %s", got)
	}
	if got := auth.ResolveSubscriptionStatus("TRIAL", now.Add(-96*time.Hour), nil, now); got != "READ_ONLY" {
		t.Fatalf("expected READ_ONLY past 3 days, got %s", got)
	}

	activeFuture := now.Add(10 * 24 * time.Hour)
	if got := auth.ResolveSubscriptionStatus("ACTIVE", now.Add(-30*24*time.Hour), &activeFuture, now); got != "ACTIVE" {
		t.Fatalf("expected ACTIVE, got %s", got)
	}

	subGrace := now.Add(-12 * time.Hour)
	if got := auth.ResolveSubscriptionStatus("ACTIVE", now, &subGrace, now); got != "GRACE" {
		t.Fatalf("expected ACTIVE expired 12h ago to be GRACE, got %s", got)
	}

	subExpired := now.Add(-5 * 24 * time.Hour)
	if got := auth.ResolveSubscriptionStatus("ACTIVE", now, &subExpired, now); got != "READ_ONLY" {
		t.Fatalf("expected ACTIVE expired 5d ago to be READ_ONLY, got %s", got)
	}

	if got := auth.ResolveSubscriptionStatus("SUSPENDED", now.Add(24*time.Hour), nil, now); got != "SUSPENDED" {
		t.Fatalf("expected SUSPENDED, got %s", got)
	}
}

func openTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping PostgreSQL integration test")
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
	return pool
}

func TestSessionRevocation(t *testing.T) {
	pool := openTestPool(t)
	svc := auth.NewService(pool, 14)
	ctx := context.Background()

	email := fmt.Sprintf("owner-rev-%d@serambi.test", time.Now().UnixNano())
	res, err := svc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Uji Revokasi",
		FullName:  "Owner Uji",
		Email:     email,
		Phone:     "08123456789",
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("RegisterTenantOwner failed: %v", err)
	}

	// Duplicate email must be rejected
	if _, err := svc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Duplikat",
		FullName:  "Owner Dua",
		Email:     email,
		Password:  "password-kuat-123",
	}); !errors.Is(err, auth.ErrEmailTaken) {
		t.Fatalf("expected ErrEmailTaken, got %v", err)
	}

	// Session works before logout
	p, err := svc.Authenticate(ctx, res.RawToken)
	if err != nil || p.Email != email || p.SubscriptionStatus != "TRIAL" {
		t.Fatalf("expected active TRIAL session, got %+v err=%v", p, err)
	}

	// Logout revokes session immediately in DB
	if err := svc.Logout(ctx, res.RawToken); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if _, err := svc.Authenticate(ctx, res.RawToken); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("expected ErrSessionInvalid after revocation, got %v", err)
	}
}

func TestTenantIsolationAntiIDOR(t *testing.T) {
	pool := openTestPool(t)
	svc := auth.NewService(pool, 14)
	ctx := context.Background()

	suffix := time.Now().UnixNano()
	tokoA, err := svc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Alpha",
		FullName:  "Owner Alpha",
		Email:     fmt.Sprintf("alpha-%d@serambi.test", suffix),
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("register Alpha: %v", err)
	}
	tokoB, err := svc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Beta",
		FullName:  "Owner Beta",
		Email:     fmt.Sprintf("beta-%d@serambi.test", suffix),
		Password:  "password-kuat-123",
	})
	if err != nil {
		t.Fatalf("register Beta: %v", err)
	}

	if tokoA.Principal.TenantID == tokoB.Principal.TenantID {
		t.Fatalf("expected distinct tenant_id values for separate stores")
	}

	settingsA, err := svc.GetTenantSettings(ctx, tokoA.Principal.TenantID)
	if err != nil {
		t.Fatalf("GetTenantSettings A: %v", err)
	}
	if settingsA.StoreName != "Toko Alpha" || settingsA.TenantID != tokoA.Principal.TenantID {
		t.Fatalf("tenant A isolation mismatch: %+v", settingsA)
	}

	settingsB, err := svc.GetTenantSettings(ctx, tokoB.Principal.TenantID)
	if err != nil {
		t.Fatalf("GetTenantSettings B: %v", err)
	}
	if settingsB.StoreName != "Toko Beta" || settingsB.TenantID == tokoA.Principal.TenantID {
		t.Fatalf("tenant B isolation mismatch: %+v", settingsB)
	}
}
