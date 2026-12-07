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
