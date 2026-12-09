package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/auth"
)

func TestGoogleOAuthExchangeAndAutoTrial(t *testing.T) {
	pool := openTestPool(t)
	svc := auth.NewService(pool, 14)
	ctx := context.Background()

	sub := fmt.Sprintf("google-sub-%d", time.Now().UnixNano())
	email := fmt.Sprintf("owner-google-%d@serambi.test", time.Now().UnixNano())

	mockGoogle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			if err := r.ParseForm(); err != nil || r.Form.Get("code") != "valid-code" {
				http.Error(w, "bad code", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "mock-access-token"})
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer mock-access-token" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(auth.GoogleUserProfile{
				Sub:           sub,
				Email:         email,
				EmailVerified: true,
				Name:          "Budi Berkah",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGoogle.Close()

	client := &auth.GoogleOAuthClient{
		ClientID:     "client-id",
		ClientSecret: "client-secret",
		RedirectURL:  "http://localhost:8080/api/v1/auth/google/callback",
		AuthURL:      mockGoogle.URL + "/auth",
		TokenURL:     mockGoogle.URL + "/token",
		UserInfoURL:  mockGoogle.URL + "/userinfo",
		HTTPClient:   mockGoogle.Client(),
	}

	profile, err := client.ExchangeAndFetchProfile(ctx, "valid-code")
	if err != nil {
		t.Fatalf("ExchangeAndFetchProfile failed: %v", err)
	}

	// First login registers tenant + OWNER + TRIAL
	first, err := svc.LoginOrRegisterWithGoogle(ctx, profile, true, "ua", "127.0.0.1")
	if err != nil {
		t.Fatalf("LoginOrRegisterWithGoogle (register) failed: %v", err)
	}
	if first.Principal.Role != "OWNER" || first.Principal.SubscriptionStatus != "TRIAL" {
		t.Fatalf("unexpected principal on Google signup: %+v", first.Principal)
	}

	// Second login reuses existing tenant & user
	second, err := svc.LoginOrRegisterWithGoogle(ctx, profile, true, "ua", "127.0.0.1")
	if err != nil {
		t.Fatalf("LoginOrRegisterWithGoogle (relogin) failed: %v", err)
	}
	if second.Principal.TenantID != first.Principal.TenantID || second.Principal.UserID != first.Principal.UserID {
		t.Fatalf("expected same tenant/user on second Google login")
	}
}

// TestRndOwnerEmailsShareOneTenant verifies that the internal R&D allowlist always lands on the
// same "Toko Oren Berkah" tenant as OWNER when SAAS_MODE=true, and never on a fresh trial store.
func TestRndOwnerEmailsShareOneTenant(t *testing.T) {
	pool := openTestPool(t)
	svc := auth.NewService(pool, 14)
	ctx := context.Background()

	profiles := []auth.GoogleUserProfile{
		{Sub: "rnd-test-sub-oren", Email: "tokoorenberkah@gmail.com", EmailVerified: true, Name: "Oren Berkah"},
		{Sub: "rnd-test-sub-alfi", Email: "Alfiseribu02@Gmail.com", EmailVerified: true, Name: "Alfi Seribu"},
		{Sub: "rnd-test-sub-asam", Email: "asamuphp@gmail.com", EmailVerified: true, Name: "Asam PHP"},
		{Sub: "rnd-test-sub-bimbel", Email: "bimbellernzentrumjbg@gmail.com", EmailVerified: true, Name: "Bimbel Jbg"},
	}

	var sharedTenantID = func() (id string) {
		for _, profile := range profiles {
			res, err := svc.LoginOrRegisterWithGoogle(ctx, profile, true, "ua", "127.0.0.1")
			if err != nil {
				t.Fatalf("LoginOrRegisterWithGoogle(%s) failed: %v", profile.Email, err)
			}
			if res.Principal.Role != "OWNER" {
				t.Fatalf("expected OWNER role for %s, got %q", profile.Email, res.Principal.Role)
			}
			if res.Principal.StoreName != "Toko Oren Berkah" {
				t.Fatalf("expected shared store name for %s, got %q", profile.Email, res.Principal.StoreName)
			}
			tenantID := fmt.Sprint(res.Principal.TenantID)
			if id == "" {
				id = tenantID
			}
			if tenantID != id {
				t.Fatalf("%s landed on tenant %s, want shared tenant %s", profile.Email, tenantID, id)
			}
		}
		return
	}()

	// Re-login must be idempotent (same tenant, no duplicate user rows).
	again, err := svc.LoginOrRegisterWithGoogle(ctx, profiles[1], true, "ua", "127.0.0.1")
	if err != nil {
		t.Fatalf("relogin failed: %v", err)
	}
	if fmt.Sprint(again.Principal.TenantID) != sharedTenantID {
		t.Fatalf("relogin moved tenant: got %s want %s", again.Principal.TenantID, sharedTenantID)
	}

	// Non-allowlisted accounts keep the normal behaviour: their own fresh tenant.
	other, err := svc.LoginOrRegisterWithGoogle(ctx, auth.GoogleUserProfile{
		Sub:           fmt.Sprintf("google-sub-other-%d", time.Now().UnixNano()),
		Email:         fmt.Sprintf("other-%d@serambi.test", time.Now().UnixNano()),
		EmailVerified: true,
		Name:          "Orang Lain",
	}, true, "ua", "127.0.0.1")
	if err != nil {
		t.Fatalf("LoginOrRegisterWithGoogle(other) failed: %v", err)
	}
	if fmt.Sprint(other.Principal.TenantID) == sharedTenantID {
		t.Fatalf("non-allowlisted account must not join the shared tenant")
	}
}

func TestStaffCreatePinLoginAndRevokeOnDeactivate(t *testing.T) {
	pool := openTestPool(t)
	svc := auth.NewService(pool, 14)
	ctx := context.Background()

	owner, err := svc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Kasir PIN",
		FullName:  "Owner PIN",
		Email:     fmt.Sprintf("owner-pin-%d@serambi.test", time.Now().UnixNano()),
		Password:  "password-owner-123",
	})
	if err != nil {
		t.Fatalf("RegisterTenantOwner failed: %v", err)
	}

	// Reject non-6-digit PIN
	if _, err := svc.CreateStaff(ctx, owner.Principal.TenantID, auth.CreateStaffInput{
		FullName: "Kasir Pagi",
		Username: "kasir1",
		PIN:      "1234",
		Role:     "STAFF",
	}); !errors.Is(err, auth.ErrInvalidPIN) {
		t.Fatalf("expected ErrInvalidPIN for 4-digit PIN, got %v", err)
	}

	staff, err := svc.CreateStaff(ctx, owner.Principal.TenantID, auth.CreateStaffInput{
		FullName: "Kasir Pagi",
		Username: "kasir1",
		PIN:      "654321",
		Role:     "STAFF",
	})
	if err != nil {
		t.Fatalf("CreateStaff failed: %v", err)
	}

	_, roster, err := svc.ListPublicStaffRoster(ctx, owner.Principal.TenantSlug)
	if err != nil || len(roster) != 1 || roster[0].Username != "kasir1" {
		t.Fatalf("unexpected public roster: %+v err=%v", roster, err)
	}

	// Wrong PIN fails
	if _, err := svc.LoginStaffPIN(ctx, owner.Principal.TenantSlug, "kasir1", "000000", "ua", "127.0.0.1"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials for wrong PIN, got %v", err)
	}

	// Correct PIN issues DB session
	staffSess, err := svc.LoginStaffPIN(ctx, owner.Principal.TenantSlug, "kasir1", "654321", "ua", "127.0.0.1")
	if err != nil || staffSess.Principal.Role != "STAFF" || staffSess.Principal.TenantID != owner.Principal.TenantID {
		t.Fatalf("LoginStaffPIN failed: %+v err=%v", staffSess, err)
	}

	// Deactivating staff revokes active DB session immediately
	inactive := false
	if _, err := svc.UpdateStaff(ctx, owner.Principal.TenantID, staff.ID, auth.UpdateStaffInput{IsActive: &inactive}); err != nil {
		t.Fatalf("UpdateStaff deactivate failed: %v", err)
	}
	if _, err := svc.Authenticate(ctx, staffSess.RawToken); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("expected deactivated staff session to be revoked immediately, got %v", err)
	}
}

func TestSessionDeviceLimitPerRole(t *testing.T) {
	pool := openTestPool(t)
	svc := auth.NewService(pool, 14)
	ctx := context.Background()

	email := fmt.Sprintf("owner-limit-%d@serambi.test", time.Now().UnixNano())
	owner1, err := svc.RegisterTenantOwner(ctx, auth.RegisterInput{
		StoreName: "Toko Batas Sesi",
		FullName:  "Owner Multi Device",
		Email:     email,
		Password:  "password-owner-123",
	})
	if err != nil {
		t.Fatalf("RegisterTenantOwner failed: %v", err)
	}

	// Owner allows up to 3 concurrent devices; 4th login evicts the oldest (owner1).
	owner2, err := svc.Login(ctx, email, "password-owner-123", "dev2", "127.0.0.2")
	if err != nil {
		t.Fatalf("owner login 2 failed: %v", err)
	}
	owner3, err := svc.Login(ctx, email, "password-owner-123", "dev3", "127.0.0.3")
	if err != nil {
		t.Fatalf("owner login 3 failed: %v", err)
	}
	owner4, err := svc.Login(ctx, email, "password-owner-123", "dev4", "127.0.0.4")
	if err != nil {
		t.Fatalf("owner login 4 failed: %v", err)
	}

	if _, err := svc.Authenticate(ctx, owner1.RawToken); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("expected oldest owner session to be revoked on 4th login, got err=%v", err)
	}
	for idx, tok := range []string{owner2.RawToken, owner3.RawToken, owner4.RawToken} {
		if _, err := svc.Authenticate(ctx, tok); err != nil {
			t.Fatalf("expected owner session %d to remain active, got %v", idx+2, err)
		}
	}

	// Staff allows 1 concurrent device (FIFO eviction on 2nd login).
	if _, err := svc.CreateStaff(ctx, owner1.Principal.TenantID, auth.CreateStaffInput{
		FullName: "Kasir Satu",
		Username: "kasir1",
		PIN:      "112233",
		Role:     "STAFF",
	}); err != nil {
		t.Fatalf("CreateStaff failed: %v", err)
	}

	staff1, err := svc.LoginStaffPIN(ctx, owner1.Principal.TenantSlug, "kasir1", "112233", "phone1", "127.0.0.10")
	if err != nil {
		t.Fatalf("staff login 1 failed: %v", err)
	}
	staff2, err := svc.LoginStaffPIN(ctx, owner1.Principal.TenantSlug, "kasir1", "112233", "phone2", "127.0.0.11")
	if err != nil {
		t.Fatalf("staff login 2 failed: %v", err)
	}
	if _, err := svc.Authenticate(ctx, staff1.RawToken); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("expected previous staff session to be revoked when logging in from 2nd device, got %v", err)
	}
	if _, err := svc.Authenticate(ctx, staff2.RawToken); err != nil {
		t.Fatalf("expected latest staff session to stay active, got %v", err)
	}
}
