package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrEmailTaken         = errors.New("email sudah terdaftar")
	ErrInvalidCredentials = errors.New("email atau password salah")
	ErrSessionInvalid     = errors.New("sesi tidak valid atau sudah berakhir")
	ErrUserInactive       = errors.New("akun pengguna nonaktif")
)

// Principal represents the authenticated actor and tenant bound to a verified DB session.
type Principal struct {
	SessionID          pgtype.UUID `json:"-"`
	TenantID           pgtype.UUID `json:"tenant_id"`
	UserID             pgtype.UUID `json:"user_id"`
	Email              string      `json:"email"`
	FullName           string      `json:"full_name"`
	Role               string      `json:"role"`
	IsSuperadmin       bool        `json:"is_superadmin"`
	TenantSlug         string      `json:"tenant_slug"`
	StoreName          string      `json:"store_name"`
	PlanCode           string      `json:"plan_code"`
	SubscriptionStatus string      `json:"subscription_status"`
}

// RegisterInput holds data required to onboard a new tenant store + OWNER user.
type RegisterInput struct {
	StoreName  string `json:"store_name"`
	FullName   string `json:"full_name"`
	Email      string `json:"email"`
	Phone      string `json:"phone"`
	Password   string `json:"password"`
	UserAgent  string `json:"-"`
	IPAddress  string `json:"-"`
}

// AuthResult contains the authenticated principal alongside the opaque session token.
type AuthResult struct {
	Principal Principal `json:"user"`
	RawToken  string    `json:"-"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Service handles multi-tenant authentication and DB-backed sessions.
type Service struct {
	pool      *pgxpool.Pool
	queries   *sqlc.Queries
	trialDays int
}

// NewService creates an auth Service backed by PostgreSQL.
func NewService(pool *pgxpool.Pool, trialDays int) *Service {
	if trialDays <= 0 {
		trialDays = 14
	}
	return &Service{
		pool:      pool,
		queries:   sqlc.New(pool),
		trialDays: trialDays,
	}
}

// RegisterTenantOwner atomically creates a tenant (TRIAL), its OWNER user, default settings, and session.
func (s *Service) RegisterTenantOwner(ctx context.Context, in RegisterInput) (AuthResult, error) {
	storeName := strings.TrimSpace(in.StoreName)
	fullName := strings.TrimSpace(in.FullName)
	email := strings.ToLower(strings.TrimSpace(in.Email))
	phone := strings.TrimSpace(in.Phone)

	if storeName == "" || fullName == "" || !strings.Contains(email, "@") {
		return AuthResult{}, errors.New("nama toko, nama lengkap, dan email valid wajib diisi")
	}

	pwHash, err := HashPassword(in.Password)
	if err != nil {
		return AuthResult{}, err
	}

	rawToken, tokenHash, err := GenerateSessionToken()
	if err != nil {
		return AuthResult{}, err
	}

	now := time.Now().UTC()
	trialEnds := now.Add(time.Duration(s.trialDays) * 24 * time.Hour)
	sessionExpires := now.Add(SessionTTL)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AuthResult{}, fmt.Errorf("begin register tx: %w", err)
	}
	defer tx.Rollback(ctx)

	q := s.queries.WithTx(tx)

	tenant, err := q.CreateTenant(ctx, sqlc.CreateTenantParams{
		Slug:               buildUniqueSlug(storeName),
		StoreName:          storeName,
		OwnerEmail:         email,
		OwnerPhone:         phone,
		PlanCode:           "STANDARD_100K",
		SubscriptionStatus: "TRIAL",
		TrialEndsAt:        pgtype.Timestamptz{Time: trialEnds, Valid: true},
	})
	if err != nil {
		if isUniqueViolation(err) {
			return AuthResult{}, ErrEmailTaken
		}
		return AuthResult{}, fmt.Errorf("create tenant: %w", err)
	}

	user, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		TenantID:     tenant.ID,
		Email:        email,
		FullName:     fullName,
		PasswordHash: pwHash,
		Role:         "OWNER",
		IsSuperadmin: false,
		IsActive:     true,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return AuthResult{}, ErrEmailTaken
		}
		return AuthResult{}, fmt.Errorf("create owner user: %w", err)
	}

	if _, err := q.CreateAppSettings(ctx, sqlc.CreateAppSettingsParams{
		TenantID:   tenant.ID,
		StoreName:  storeName,
		StorePhone: phone,
	}); err != nil {
		return AuthResult{}, fmt.Errorf("create app settings: %w", err)
	}

	sess, err := q.CreateSession(ctx, sqlc.CreateSessionParams{
		TenantID:  tenant.ID,
		UserID:    user.ID,
		TokenHash: tokenHash,
		UserAgent: trimMax(in.UserAgent, 255),
		IpAddress: trimMax(in.IPAddress, 64),
		ExpiresAt: pgtype.Timestamptz{Time: sessionExpires, Valid: true},
	})
	if err != nil {
		return AuthResult{}, fmt.Errorf("create session: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return AuthResult{}, fmt.Errorf("commit register tx: %w", err)
	}

	return AuthResult{
		Principal: Principal{
			SessionID:          sess.ID,
			TenantID:           tenant.ID,
			UserID:             user.ID,
			Email:              user.Email,
			FullName:           user.FullName,
			Role:               user.Role,
			IsSuperadmin:       user.IsSuperadmin,
			TenantSlug:         tenant.Slug,
			StoreName:          tenant.StoreName,
			PlanCode:           tenant.PlanCode,
			SubscriptionStatus: ResolveSubscriptionStatus(tenant.SubscriptionStatus, trialEnds, nil, now),
		},
		RawToken:  rawToken,
		ExpiresAt: sessionExpires,
	}, nil
}

// Login authenticates email + password and persists a new revocable DB session.
func (s *Service) Login(ctx context.Context, email, password, userAgent, ipAddr string) (AuthResult, error) {
	cleanEmail := strings.ToLower(strings.TrimSpace(email))
	if cleanEmail == "" || password == "" {
		return AuthResult{}, ErrInvalidCredentials
	}

	user, err := s.queries.GetUserByEmail(ctx, cleanEmail)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AuthResult{}, ErrInvalidCredentials
		}
		return AuthResult{}, fmt.Errorf("lookup user: %w", err)
	}

	if !user.IsActive {
		return AuthResult{}, ErrUserInactive
	}

	ok, err := VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		return AuthResult{}, ErrInvalidCredentials
	}

	tenant, err := s.queries.GetTenantByID(ctx, user.TenantID)
	if err != nil {
		return AuthResult{}, fmt.Errorf("lookup tenant: %w", err)
	}

	rawToken, tokenHash, err := GenerateSessionToken()
	if err != nil {
		return AuthResult{}, err
	}

	now := time.Now().UTC()
	sessionExpires := now.Add(SessionTTL)

	sess, err := s.queries.CreateSession(ctx, sqlc.CreateSessionParams{
		TenantID:  user.TenantID,
		UserID:    user.ID,
		TokenHash: tokenHash,
		UserAgent: trimMax(userAgent, 255),
		IpAddress: trimMax(ipAddr, 64),
		ExpiresAt: pgtype.Timestamptz{Time: sessionExpires, Valid: true},
	})
	if err != nil {
		return AuthResult{}, fmt.Errorf("create session: %w", err)
	}

	var subEnds *time.Time
	if tenant.SubscriptionEndsAt.Valid {
		t := tenant.SubscriptionEndsAt.Time
		subEnds = &t
	}

	return AuthResult{
		Principal: Principal{
			SessionID:          sess.ID,
			TenantID:           tenant.ID,
			UserID:             user.ID,
			Email:              user.Email,
			FullName:           user.FullName,
			Role:               user.Role,
			IsSuperadmin:       user.IsSuperadmin,
			TenantSlug:         tenant.Slug,
			StoreName:          tenant.StoreName,
			PlanCode:           tenant.PlanCode,
			SubscriptionStatus: ResolveSubscriptionStatus(tenant.SubscriptionStatus, tenant.TrialEndsAt.Time, subEnds, now),
		},
		RawToken:  rawToken,
		ExpiresAt: sessionExpires,
	}, nil
}

// Logout immediately revokes the session in PostgreSQL.
func (s *Service) Logout(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return nil
	}
	return s.queries.RevokeSessionByHash(ctx, HashSessionToken(rawToken))
}

// Authenticate validates an opaque session token against unrevoked, unexpired DB sessions.
func (s *Service) Authenticate(ctx context.Context, rawToken string) (Principal, error) {
	if rawToken == "" {
		return Principal{}, ErrSessionInvalid
	}
	row, err := s.queries.GetSessionPrincipalByHash(ctx, HashSessionToken(rawToken))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Principal{}, ErrSessionInvalid
		}
		return Principal{}, fmt.Errorf("authenticate session: %w", err)
	}
	if !row.UserIsActive {
		return Principal{}, ErrUserInactive
	}

	var subEnds *time.Time
	if row.SubscriptionEndsAt.Valid {
		t := row.SubscriptionEndsAt.Time
		subEnds = &t
	}

	return Principal{
		SessionID:          row.SessionID,
		TenantID:           row.TenantID,
		UserID:             row.UserID,
		Email:              row.Email,
		FullName:           row.FullName,
		Role:               row.Role,
		IsSuperadmin:       row.IsSuperadmin,
		TenantSlug:         row.TenantSlug,
		StoreName:          row.StoreName,
		PlanCode:           row.PlanCode,
		SubscriptionStatus: ResolveSubscriptionStatus(row.SubscriptionStatus, row.TrialEndsAt.Time, subEnds, time.Now().UTC()),
	}, nil
}

// GetTenantSettings returns app_settings strictly scoped by the authenticated tenantID.
func (s *Service) GetTenantSettings(ctx context.Context, tenantID pgtype.UUID) (sqlc.AppSetting, error) {
	return s.queries.GetAppSettingsByTenantID(ctx, tenantID)
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func buildUniqueSlug(storeName string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(storeName) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		case !lastDash && b.Len() > 0:
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 28 {
			break
		}
	}
	base := strings.Trim(b.String(), "-")
	if base == "" {
		base = "toko"
	}
	suf := make([]byte, 3)
	_, _ = rand.Read(suf)
	return base + "-" + hex.EncodeToString(suf)
}

func trimMax(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
