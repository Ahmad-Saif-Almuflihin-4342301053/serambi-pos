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
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/qris"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrEmailTaken         = errors.New("email sudah terdaftar")
	ErrUsernameTaken      = errors.New("username kasir sudah digunakan di toko ini")
	ErrInvalidCredentials = errors.New("email/PIN atau kredensial salah")
	ErrSessionInvalid     = errors.New("sesi tidak valid atau sudah berakhir")
	ErrUserInactive       = errors.New("akun pengguna nonaktif")
	ErrStaffNotFound      = errors.New("akun kasir tidak ditemukan")
	ErrRegistrationClosed = errors.New("pendaftaran toko baru ditutup (SAAS_MODE=false)")
	ErrInvalidSettings    = errors.New("pengaturan toko tidak valid")
)

// Tenant sharing rules for internal R&D Google accounts (active only when SAAS_MODE=true).
const (
	// rndTenantAnchorEmail is the Google account that anchors the shared "Toko Oren Berkah" tenant.
	rndTenantAnchorEmail = "tokoorenberkah@gmail.com"
	// rndSharedTenantStoreName is used only when the shared tenant has to be provisioned.
	rndSharedTenantStoreName = "Toko Oren Berkah"
)

// rndOwnerEmails lists internal R&D Google accounts that must always land on the shared tenant as OWNER.
var rndOwnerEmails = map[string]struct{}{
	"tokoorenberkah@gmail.com":       {},
	"alfiseribu02@gmail.com":         {},
	"asamuphp@gmail.com":             {},
	"bimbellernzentrumjbg@gmail.com": {},
}

// isRndOwnerEmail reports whether email belongs to the internal R&D OWNER allowlist (case-insensitive).
func isRndOwnerEmail(email string) bool {
	_, ok := rndOwnerEmails[strings.ToLower(strings.TrimSpace(email))]
	return ok
}

// Principal represents the authenticated actor and tenant bound to a verified DB session.
type Principal struct {
	SessionID          pgtype.UUID `json:"-"`
	TenantID           pgtype.UUID `json:"tenant_id"`
	UserID             pgtype.UUID `json:"user_id"`
	Email              string      `json:"email,omitempty"`
	Username           string      `json:"username,omitempty"`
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
	StoreName string `json:"store_name"`
	FullName  string `json:"full_name"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
	Password  string `json:"password"`
	UserAgent string `json:"-"`
	IPAddress string `json:"-"`
}

// CreateStaffInput holds owner-supplied details to provision a kasir/manager PIN account.
type CreateStaffInput struct {
	FullName string `json:"full_name"`
	Username string `json:"username"`
	PIN      string `json:"pin"`
	Role     string `json:"role"`
}

// UpdateStaffInput allows Owner to toggle active status or reset the 6-digit PIN.
type UpdateStaffInput struct {
	IsActive *bool   `json:"is_active,omitempty"`
	PIN      *string `json:"pin,omitempty"`
}

// StaffSummary is returned to Owner when managing store staff (never includes hashes).
type StaffSummary struct {
	ID       pgtype.UUID `json:"id"`
	Username string      `json:"username"`
	FullName string      `json:"full_name"`
	Role     string      `json:"role"`
	IsActive bool        `json:"is_active"`
}

// StaffRosterEntry is returned to a shared store terminal for quick name selection before entering a 6-digit PIN.
type StaffRosterEntry struct {
	Username string `json:"username"`
	FullName string `json:"full_name"`
	Role     string `json:"role"`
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

func (s *Service) issueSessionForUser(ctx context.Context, user sqlc.User, tenant sqlc.Tenant, userAgent, ipAddr string) (AuthResult, error) {
	if !user.IsActive {
		return AuthResult{}, ErrUserInactive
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
	if maxSess := maxSessionsForRole(user.Role); maxSess > 0 {
		if err := s.queries.RevokeOverflowUserSessions(ctx, sqlc.RevokeOverflowUserSessionsParams{
			TenantID: user.TenantID,
			UserID:   user.ID,
			Offset:   maxSess,
		}); err != nil {
			return AuthResult{}, fmt.Errorf("enforce session limit: %w", err)
		}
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
			Email:              user.Email.String,
			Username:           user.Username,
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

func maxSessionsForRole(role string) int32 {
	if strings.EqualFold(strings.TrimSpace(role), "STAFF") {
		return 1
	}
	return 3
}

func (s *Service) createTenantWithOwner(ctx context.Context, storeName, fullName, email, phone, pwHash, googleSub, ua, ip string) (AuthResult, error) {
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
		Email:        pgtype.Text{String: email, Valid: email != ""},
		GoogleSub:    pgtype.Text{String: googleSub, Valid: googleSub != ""},
		Username:     "",
		FullName:     fullName,
		PasswordHash: pwHash,
		PinHash:      "",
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
		UserAgent: trimMax(ua, 255),
		IpAddress: trimMax(ip, 64),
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
			Email:              user.Email.String,
			Username:           user.Username,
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

	return s.createTenantWithOwner(ctx, storeName, fullName, email, phone, pwHash, "", in.UserAgent, in.IPAddress)
}

// LoginOrRegisterWithGoogle logs in an existing Google/email Owner or provisions a new TRIAL store when saasMode is true.
func (s *Service) LoginOrRegisterWithGoogle(ctx context.Context, profile GoogleUserProfile, saasMode bool, ua, ip string) (AuthResult, error) {
	email, sub, err := normalizeGoogleIdentity(profile)
	if err != nil {
		return AuthResult{}, err
	}

	// Internal R&D accounts always share the "Toko Oren Berkah" tenant as OWNER in SaaS mode.
	if saasMode && isRndOwnerEmail(email) {
		return s.loginRndSharedOwner(ctx, email, sub, profile.Name, ua, ip)
	}

	if res, found, err := s.tryGoogleSubLogin(ctx, sub, ua, ip); found || err != nil {
		return res, err
	}
	if res, found, err := s.tryEmailLoginWithLink(ctx, email, sub, ua, ip); found || err != nil {
		return res, err
	}

	return s.registerTrialTenant(ctx, profile, email, sub, saasMode, ua, ip)
}

// normalizeGoogleIdentity trims and validates the Google identity fields required for auth.
func normalizeGoogleIdentity(profile GoogleUserProfile) (email, sub string, err error) {
	email = strings.ToLower(strings.TrimSpace(profile.Email))
	sub = strings.TrimSpace(profile.Sub)
	if sub == "" || !strings.Contains(email, "@") {
		return "", "", ErrInvalidCredentials
	}
	return email, sub, nil
}

// tryGoogleSubLogin issues a session when the Google subject already belongs to a user.
// found is false with a nil error when no user matches, letting the caller try the next strategy.
func (s *Service) tryGoogleSubLogin(ctx context.Context, sub, ua, ip string) (AuthResult, bool, error) {
	user, err := s.queries.GetUserByGoogleSub(ctx, pgtype.Text{String: sub, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return AuthResult{}, false, nil
	}
	if err != nil {
		return AuthResult{}, false, fmt.Errorf("lookup google_sub: %w", err)
	}
	res, err := s.loadTenantAndIssueSession(ctx, user, ua, ip)
	return res, true, err
}

// tryEmailLoginWithLink links the Google subject to an existing email account and issues a session.
// found is false with a nil error when no user matches the email.
func (s *Service) tryEmailLoginWithLink(ctx context.Context, email, sub, ua, ip string) (AuthResult, bool, error) {
	user, err := s.queries.GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return AuthResult{}, false, nil
	}
	if err != nil {
		return AuthResult{}, false, fmt.Errorf("lookup email: %w", err)
	}
	if err := s.queries.LinkUserGoogleSub(ctx, sqlc.LinkUserGoogleSubParams{
		ID:        user.ID,
		GoogleSub: pgtype.Text{String: sub, Valid: true},
		TenantID:  user.TenantID,
	}); err != nil {
		return AuthResult{}, false, fmt.Errorf("link google_sub: %w", err)
	}
	res, err := s.loadTenantAndIssueSession(ctx, user, ua, ip)
	return res, true, err
}

// loadTenantAndIssueSession fetches the tenant of an authenticated user and opens a session for it.
func (s *Service) loadTenantAndIssueSession(ctx context.Context, user sqlc.User, ua, ip string) (AuthResult, error) {
	tenant, err := s.queries.GetTenantByID(ctx, user.TenantID)
	if err != nil {
		return AuthResult{}, fmt.Errorf("lookup tenant: %w", err)
	}
	return s.issueSessionForUser(ctx, user, tenant, ua, ip)
}

// registerTrialTenant provisions a new TRIAL store for an unknown Google identity when registration is open.
func (s *Service) registerTrialTenant(ctx context.Context, profile GoogleUserProfile, email, sub string, saasMode bool, ua, ip string) (AuthResult, error) {
	if !saasMode {
		return AuthResult{}, ErrRegistrationClosed
	}
	fullName := strings.TrimSpace(profile.Name)
	if fullName == "" {
		fullName = strings.Split(email, "@")[0]
	}
	storeName := "Toko " + fullName
	return s.createTenantWithOwner(ctx, storeName, fullName, email, "", "", sub, ua, ip)
}

// loginRndSharedOwner binds an internal R&D Google account to the single "Toko Oren Berkah"
// tenant as OWNER, creating the tenant + app settings if it does not yet exist.
func (s *Service) loginRndSharedOwner(ctx context.Context, email, sub, name, ua, ip string) (AuthResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AuthResult{}, fmt.Errorf("begin shared owner tx: %w", err)
	}
	defer tx.Rollback(ctx)

	q := s.queries.WithTx(tx)

	tenant, err := s.resolveRndSharedTenant(ctx, q)
	if err != nil {
		return AuthResult{}, err
	}

	user, err := ensureRndSharedOwnerUser(ctx, q, tenant, email, sub, name)
	if err != nil {
		return AuthResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return AuthResult{}, fmt.Errorf("commit shared owner tx: %w", err)
	}

	return s.issueSessionForUser(ctx, user, tenant, ua, ip)
}

// ensureRndSharedOwnerUser reuses, re-attaches, or creates the OWNER user row bound to
// the shared tenant, falling back to the email local-part when the Google name is empty.
func ensureRndSharedOwnerUser(ctx context.Context, q *sqlc.Queries, tenant sqlc.Tenant, email, sub, name string) (sqlc.User, error) {
	fullName := strings.TrimSpace(name)
	if fullName == "" {
		fullName = strings.Split(email, "@")[0]
	}

	user, err := q.GetUserByEmail(ctx, email)
	switch {
	case err == nil:
		// Reuse the existing user row, but make sure it lives on the shared tenant as OWNER
		// with the Google subject linked (covers legacy rows provisioned on a stray tenant).
		return reattachRndSharedOwnerIfNeeded(ctx, q, user, tenant, sub)
	case errors.Is(err, pgx.ErrNoRows):
		user, err = q.CreateUser(ctx, sqlc.CreateUserParams{
			TenantID:     tenant.ID,
			Email:        pgtype.Text{String: email, Valid: true},
			GoogleSub:    pgtype.Text{String: sub, Valid: sub != ""},
			Username:     "",
			FullName:     fullName,
			PasswordHash: "",
			PinHash:      "",
			Role:         "OWNER",
			IsSuperadmin: false,
			IsActive:     true,
		})
		if err != nil {
			return sqlc.User{}, fmt.Errorf("create shared tenant owner: %w", err)
		}
		return user, nil
	default:
		return sqlc.User{}, fmt.Errorf("lookup shared tenant owner: %w", err)
	}
}

// reattachRndSharedOwnerIfNeeded keeps the existing user row untouched only when it is
// already the shared tenant's OWNER with the Google subject linked; otherwise it
// re-attaches it to the shared tenant as OWNER.
func reattachRndSharedOwnerIfNeeded(ctx context.Context, q *sqlc.Queries, user sqlc.User, tenant sqlc.Tenant, sub string) (sqlc.User, error) {
	// Negation of: TenantID != tenant.ID || Role != "OWNER" || GoogleSub.String != sub
	// (only .String is compared, exactly like the original — NULL/empty GoogleSub with
	// sub == "" still counts as linked and skips the re-attach).
	if user.TenantID == tenant.ID && user.Role == "OWNER" && user.GoogleSub.String == sub {
		return user, nil
	}

	user, err := q.AttachUserToTenantAsOwner(ctx, sqlc.AttachUserToTenantAsOwnerParams{
		UserID:    user.ID,
		TenantID:  tenant.ID,
		GoogleSub: sub,
	})
	if err != nil {
		return sqlc.User{}, fmt.Errorf("attach shared tenant owner: %w", err)
	}
	return user, nil
}

// resolveRndSharedTenant finds the shared "Toko Oren Berkah" tenant (by anchor owner email,
// then by store name) and provisions it with TRIAL settings when it does not exist yet.
func (s *Service) resolveRndSharedTenant(ctx context.Context, q *sqlc.Queries) (sqlc.Tenant, error) {
	tenant, err := q.GetTenantByOwnerEmail(ctx, rndTenantAnchorEmail)
	if err == nil {
		return tenant, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.Tenant{}, fmt.Errorf("lookup shared tenant by owner email: %w", err)
	}

	tenant, err = q.GetTenantByStoreName(ctx, rndSharedTenantStoreName)
	if err == nil {
		return tenant, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.Tenant{}, fmt.Errorf("lookup shared tenant by store name: %w", err)
	}

	trialEnds := time.Now().UTC().Add(time.Duration(s.trialDays) * 24 * time.Hour)
	tenant, err = q.CreateTenant(ctx, sqlc.CreateTenantParams{
		Slug:               buildUniqueSlug(rndSharedTenantStoreName),
		StoreName:          rndSharedTenantStoreName,
		OwnerEmail:         rndTenantAnchorEmail,
		OwnerPhone:         "",
		PlanCode:           "STANDARD_100K",
		SubscriptionStatus: "TRIAL",
		TrialEndsAt:        pgtype.Timestamptz{Time: trialEnds, Valid: true},
	})
	if err != nil {
		return sqlc.Tenant{}, fmt.Errorf("create shared tenant: %w", err)
	}
	if _, err := q.CreateAppSettings(ctx, sqlc.CreateAppSettingsParams{
		TenantID:  tenant.ID,
		StoreName: rndSharedTenantStoreName,
	}); err != nil {
		return sqlc.Tenant{}, fmt.Errorf("create shared tenant settings: %w", err)
	}
	return tenant, nil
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

	ok, err := VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		return AuthResult{}, ErrInvalidCredentials
	}

	tenant, err := s.queries.GetTenantByID(ctx, user.TenantID)
	if err != nil {
		return AuthResult{}, fmt.Errorf("lookup tenant: %w", err)
	}
	return s.issueSessionForUser(ctx, user, tenant, userAgent, ipAddr)
}

// CreateStaff provisions an owner-managed kasir/manager user with a 6-digit Argon2id PIN.
func (s *Service) CreateStaff(ctx context.Context, tenantID pgtype.UUID, in CreateStaffInput) (StaffSummary, error) {
	fullName := strings.TrimSpace(in.FullName)
	username := strings.ToLower(strings.TrimSpace(in.Username))
	role := strings.ToUpper(strings.TrimSpace(in.Role))
	if role == "" {
		role = "STAFF"
	}
	if role != "STAFF" && role != "MANAGER" {
		return StaffSummary{}, errors.New("role karyawan harus STAFF atau MANAGER")
	}
	if fullName == "" || len(username) < 2 || strings.ContainsAny(username, " \t\r\n") {
		return StaffSummary{}, errors.New("nama lengkap dan username tanpa spasi wajib diisi")
	}

	pinHash, err := HashPIN(strings.TrimSpace(in.PIN))
	if err != nil {
		return StaffSummary{}, err
	}

	row, err := s.queries.CreateStaffUser(ctx, sqlc.CreateStaffUserParams{
		TenantID: tenantID,
		Username: username,
		FullName: fullName,
		PinHash:  pinHash,
		Role:     role,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return StaffSummary{}, ErrUsernameTaken
		}
		return StaffSummary{}, fmt.Errorf("create staff user: %w", err)
	}

	return StaffSummary{
		ID:       row.ID,
		Username: row.Username,
		FullName: row.FullName,
		Role:     row.Role,
		IsActive: row.IsActive,
	}, nil
}

// ListTenantStaff lists staff and manager accounts belonging to tenantID.
func (s *Service) ListTenantStaff(ctx context.Context, tenantID pgtype.UUID) ([]StaffSummary, error) {
	rows, err := s.queries.ListStaffUsersByTenant(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list staff: %w", err)
	}
	out := make([]StaffSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, StaffSummary{
			ID:       r.ID,
			Username: r.Username,
			FullName: r.FullName,
			Role:     r.Role,
			IsActive: r.IsActive,
		})
	}
	return out, nil
}

// ListPublicStaffRoster returns active kasir names/usernames for a store slug so shared terminals can pick a kasir before PIN entry.
func (s *Service) ListPublicStaffRoster(ctx context.Context, tenantSlug string) (string, []StaffRosterEntry, error) {
	slug := strings.TrimSpace(tenantSlug)
	if slug == "" {
		return "", nil, errors.New("kode toko wajib diisi")
	}
	tenant, err := s.queries.GetTenantBySlug(ctx, slug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil, ErrStaffNotFound
		}
		return "", nil, fmt.Errorf("lookup tenant slug: %w", err)
	}
	rows, err := s.queries.ListPublicStaffRosterBySlug(ctx, slug)
	if err != nil {
		return "", nil, fmt.Errorf("list public staff roster: %w", err)
	}
	roster := make([]StaffRosterEntry, 0, len(rows))
	for _, r := range rows {
		roster = append(roster, StaffRosterEntry{
			Username: r.Username,
			FullName: r.FullName,
			Role:     r.Role,
		})
	}
	return tenant.StoreName, roster, nil
}

// UpdateStaff updates active status and/or 6-digit PIN for a tenant's staff member; deactivating revokes all DB sessions immediately.
func (s *Service) UpdateStaff(ctx context.Context, tenantID, staffID pgtype.UUID, in UpdateStaffInput) (StaffSummary, error) {
	var updated sqlc.UpdateStaffActiveStatusRow

	pinRow, pinFound, err := s.updateStaffPinIfChanged(ctx, tenantID, staffID, in.PIN)
	if err != nil {
		return StaffSummary{}, err
	}
	if pinFound {
		updated = pinRow
	}

	activeRow, activeFound, err := s.updateStaffActiveIfChanged(ctx, tenantID, staffID, in.IsActive)
	if err != nil {
		return StaffSummary{}, err
	}
	if activeFound {
		updated = activeRow
	}

	if !pinFound && !activeFound {
		return StaffSummary{}, errors.New("tidak ada perubahan yang dikirim")
	}

	return StaffSummary{
		ID:       updated.ID,
		Username: updated.Username,
		FullName: updated.FullName,
		Role:     updated.Role,
		IsActive: updated.IsActive,
	}, nil
}

// updateStaffPinIfChanged hashes and persists a new PIN when a non-blank PIN is given; returns the updated row and whether a change was applied.
func (s *Service) updateStaffPinIfChanged(ctx context.Context, tenantID, staffID pgtype.UUID, pin *string) (sqlc.UpdateStaffActiveStatusRow, bool, error) {
	if pin == nil || strings.TrimSpace(*pin) == "" {
		return sqlc.UpdateStaffActiveStatusRow{}, false, nil
	}
	pinHash, err := HashPIN(strings.TrimSpace(*pin))
	if err != nil {
		return sqlc.UpdateStaffActiveStatusRow{}, false, err
	}
	r, err := s.queries.UpdateStaffPin(ctx, sqlc.UpdateStaffPinParams{
		ID:       staffID,
		TenantID: tenantID,
		PinHash:  pinHash,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.UpdateStaffActiveStatusRow{}, false, ErrStaffNotFound
		}
		return sqlc.UpdateStaffActiveStatusRow{}, false, fmt.Errorf("update staff pin: %w", err)
	}
	return sqlc.UpdateStaffActiveStatusRow(r), true, nil
}

// updateStaffActiveIfChanged persists an active-status change and revokes all sessions on deactivation; returns the updated row and whether a change was applied.
func (s *Service) updateStaffActiveIfChanged(ctx context.Context, tenantID, staffID pgtype.UUID, isActive *bool) (sqlc.UpdateStaffActiveStatusRow, bool, error) {
	if isActive == nil {
		return sqlc.UpdateStaffActiveStatusRow{}, false, nil
	}
	r, err := s.queries.UpdateStaffActiveStatus(ctx, sqlc.UpdateStaffActiveStatusParams{
		ID:       staffID,
		TenantID: tenantID,
		IsActive: *isActive,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.UpdateStaffActiveStatusRow{}, false, ErrStaffNotFound
		}
		return sqlc.UpdateStaffActiveStatusRow{}, false, fmt.Errorf("update staff active status: %w", err)
	}
	if !*isActive {
		if err := s.queries.RevokeAllUserSessions(ctx, sqlc.RevokeAllUserSessionsParams{
			TenantID: tenantID,
			UserID:   staffID,
		}); err != nil {
			return sqlc.UpdateStaffActiveStatusRow{}, false, fmt.Errorf("revoke deactivated staff sessions: %w", err)
		}
	}
	return r, true, nil
}

// LoginStaffPIN verifies tenant slug + staff username + 6-digit PIN and issues a DB session.
func (s *Service) LoginStaffPIN(ctx context.Context, tenantSlug, username, pin, ua, ip string) (AuthResult, error) {
	slug := strings.TrimSpace(tenantSlug)
	uname := strings.ToLower(strings.TrimSpace(username))
	if slug == "" || uname == "" || !IsValidSixDigitPIN(strings.TrimSpace(pin)) {
		return AuthResult{}, ErrInvalidCredentials
	}

	user, err := s.queries.GetStaffByTenantSlugAndUsername(ctx, sqlc.GetStaffByTenantSlugAndUsernameParams{
		Slug:  slug,
		Lower: uname,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AuthResult{}, ErrInvalidCredentials
		}
		return AuthResult{}, fmt.Errorf("lookup staff user: %w", err)
	}

	ok, err := VerifyPIN(strings.TrimSpace(pin), user.PinHash)
	if err != nil || !ok {
		return AuthResult{}, ErrInvalidCredentials
	}

	tenant, err := s.queries.GetTenantByID(ctx, user.TenantID)
	if err != nil {
		return AuthResult{}, fmt.Errorf("lookup tenant: %w", err)
	}
	return s.issueSessionForUser(ctx, user, tenant, ua, ip)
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
		Email:              row.Email.String,
		Username:           row.Username,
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

// UpdateSettingsInput allows partial updates to tenant app_settings.
type UpdateSettingsInput struct {
	StoreName                 *string  `json:"store_name"`
	StoreAddress              *string  `json:"store_address"`
	StorePhone                *string  `json:"store_phone"`
	QrisStaticPayload         *string  `json:"qris_static_payload"`
	StaffPaymentMode          *string  `json:"staff_payment_mode"`
	StaffCashApprovalLimit    *int64   `json:"staff_cash_approval_limit"`
	CashDropLimit             *int64   `json:"cash_drop_limit"`
	StaffAccessPolicy         *string  `json:"staff_access_policy"`
	AllowedWifiIP             *string  `json:"allowed_wifi_ip"`
	StoreLat                  *float64 `json:"store_lat"`
	StoreLng                  *float64 `json:"store_lng"`
	StoreGpsRadiusMeters      *int32   `json:"store_gps_radius_meters"`
	FeatureBlindCashShift     *bool    `json:"feature_blind_cash_shift"`
	FeatureBatchExpiry        *bool    `json:"feature_batch_expiry"`
	FeatureTelegramAlert      *bool    `json:"feature_telegram_alert"`
	FeatureAllowNegativeStock *bool    `json:"feature_allow_negative_stock"`
}

// UpdateTenantSettings validates and updates app_settings for the authenticated tenant.
func (s *Service) UpdateTenantSettings(ctx context.Context, tenantID pgtype.UUID, in UpdateSettingsInput) (sqlc.AppSetting, error) {
	cur, err := s.queries.GetAppSettingsByTenantID(ctx, tenantID)
	if err != nil {
		return sqlc.AppSetting{}, err
	}

	// Urutan mutator HARUS mengikuti urutan validasi asli: menentukan prioritas error.
	for _, apply := range []func(*sqlc.AppSetting, UpdateSettingsInput) error{
		applyBasicSettings,
		applyQrisSetting,
		applyStaffPaymentMode,
		applyCashLimits,
		applyStaffAccessPolicy,
		applyLocationSettings,
		applyFeatureFlags,
	} {
		if err := apply(&cur, in); err != nil {
			return sqlc.AppSetting{}, err
		}
	}

	return s.queries.UpdateAppSettings(ctx, sqlc.UpdateAppSettingsParams{
		TenantID:                  tenantID,
		StoreName:                 cur.StoreName,
		StoreAddress:              cur.StoreAddress,
		StorePhone:                cur.StorePhone,
		QrisStaticPayload:         cur.QrisStaticPayload,
		StaffPaymentMode:          cur.StaffPaymentMode,
		StaffCashApprovalLimit:    cur.StaffCashApprovalLimit,
		CashDropLimit:             cur.CashDropLimit,
		StaffAccessPolicy:         cur.StaffAccessPolicy,
		AllowedWifiIp:             cur.AllowedWifiIp,
		StoreLat:                  cur.StoreLat,
		StoreLng:                  cur.StoreLng,
		StoreGpsRadiusMeters:      cur.StoreGpsRadiusMeters,
		FeatureBlindCashShift:     cur.FeatureBlindCashShift,
		FeatureBatchExpiry:        cur.FeatureBatchExpiry,
		FeatureTelegramAlert:      cur.FeatureTelegramAlert,
		FeatureAllowNegativeStock: cur.FeatureAllowNegativeStock,
	})
}

// applyBasicSettings validates store_name (min 2 chars) and trims address/phone.
func applyBasicSettings(cur *sqlc.AppSetting, in UpdateSettingsInput) error {
	if in.StoreName != nil {
		v := strings.TrimSpace(*in.StoreName)
		if len(v) < 2 {
			return fmt.Errorf("%w: nama toko minimal 2 karakter", ErrInvalidSettings)
		}
		cur.StoreName = v
	}
	if in.StoreAddress != nil {
		cur.StoreAddress = strings.TrimSpace(*in.StoreAddress)
	}
	if in.StorePhone != nil {
		cur.StorePhone = strings.TrimSpace(*in.StorePhone)
	}
	return nil
}

// applyQrisSetting validates the static QRIS payload only when non-empty.
func applyQrisSetting(cur *sqlc.AppSetting, in UpdateSettingsInput) error {
	if in.QrisStaticPayload == nil {
		return nil
	}
	rawQris := strings.TrimSpace(*in.QrisStaticPayload)
	if rawQris != "" {
		if _, err := qris.ValidatePayload(rawQris); err != nil {
			return fmt.Errorf("%w: %s", ErrInvalidSettings, err.Error())
		}
	}
	cur.QrisStaticPayload = rawQris
	return nil
}

// applyStaffPaymentMode validates the cashier payment mode against the allowed set.
func applyStaffPaymentMode(cur *sqlc.AppSetting, in UpdateSettingsInput) error {
	if in.StaffPaymentMode == nil {
		return nil
	}
	mode := strings.ToUpper(strings.TrimSpace(*in.StaffPaymentMode))
	if mode != "HYBRID" && mode != "APPROVAL_ONLY" && mode != "DIRECT_PAY" {
		return fmt.Errorf("%w: mode pembayaran kasir tidak valid", ErrInvalidSettings)
	}
	cur.StaffPaymentMode = mode
	return nil
}

// applyCashLimits rejects negative staff cash approval and cash drop limits.
func applyCashLimits(cur *sqlc.AppSetting, in UpdateSettingsInput) error {
	if in.StaffCashApprovalLimit != nil {
		if *in.StaffCashApprovalLimit < 0 {
			return fmt.Errorf("%w: batas tunai kasir tidak boleh negatif", ErrInvalidSettings)
		}
		cur.StaffCashApprovalLimit = *in.StaffCashApprovalLimit
	}
	if in.CashDropLimit != nil {
		if *in.CashDropLimit < 0 {
			return fmt.Errorf("%w: batas setor kas tidak boleh negatif", ErrInvalidSettings)
		}
		cur.CashDropLimit = *in.CashDropLimit
	}
	return nil
}

// applyStaffAccessPolicy validates the staff access policy against the allowed set.
func applyStaffAccessPolicy(cur *sqlc.AppSetting, in UpdateSettingsInput) error {
	if in.StaffAccessPolicy == nil {
		return nil
	}
	pol := strings.ToUpper(strings.TrimSpace(*in.StaffAccessPolicy))
	if pol != "OFF" && pol != "WIFI_ONLY" && pol != "GPS_RADIUS" && pol != "WIFI_OR_GPS" {
		return fmt.Errorf("%w: kebijakan akses kasir tidak valid", ErrInvalidSettings)
	}
	cur.StaffAccessPolicy = pol
	return nil
}

// applyLocationSettings trims the allowed WiFi IP and validates the GPS radius.
func applyLocationSettings(cur *sqlc.AppSetting, in UpdateSettingsInput) error {
	if in.AllowedWifiIP != nil {
		cur.AllowedWifiIp = strings.TrimSpace(*in.AllowedWifiIP)
	}
	if in.StoreLat != nil {
		cur.StoreLat = *in.StoreLat
	}
	if in.StoreLng != nil {
		cur.StoreLng = *in.StoreLng
	}
	if in.StoreGpsRadiusMeters != nil {
		if *in.StoreGpsRadiusMeters <= 0 {
			return fmt.Errorf("%w: radius GPS harus > 0 meter", ErrInvalidSettings)
		}
		cur.StoreGpsRadiusMeters = *in.StoreGpsRadiusMeters
	}
	return nil
}

// applyFeatureFlags applies optional boolean feature toggles.
func applyFeatureFlags(cur *sqlc.AppSetting, in UpdateSettingsInput) error {
	if in.FeatureBlindCashShift != nil {
		cur.FeatureBlindCashShift = *in.FeatureBlindCashShift
	}
	if in.FeatureBatchExpiry != nil {
		cur.FeatureBatchExpiry = *in.FeatureBatchExpiry
	}
	if in.FeatureTelegramAlert != nil {
		cur.FeatureTelegramAlert = *in.FeatureTelegramAlert
	}
	if in.FeatureAllowNegativeStock != nil {
		cur.FeatureAllowNegativeStock = *in.FeatureAllowNegativeStock
	}
	return nil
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
		if b.Len() >= 12 {
			break
		}
	}
	base := strings.Trim(b.String(), "-")
	if base == "" {
		base = "toko"
	}
	suf := make([]byte, 2)
	_, _ = rand.Read(suf)
	return base + "-" + hex.EncodeToString(suf)
}

func trimMax(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
