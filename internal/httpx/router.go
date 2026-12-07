package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/auth"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/config"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgtype"
)

const oauthStateCookieName = "serambi_oauth_state"

// DBPinger checks database connectivity for /healthz.
type DBPinger interface {
	Ping(ctx context.Context) error
}

// NewRouter builds the main HTTP router with API endpoints and embedded static UI.
func NewRouter(cfg config.Config, pinger DBPinger, authSvc *auth.Service, staticFS fs.FS, googleClient ...*auth.GoogleOAuthClient) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(CSRFOriginMiddleware(cfg.AllowedOrigins))

	loginLimiter := NewLoginRateLimiter(12, 5*time.Minute)

	var oauthClient *auth.GoogleOAuthClient
	if len(googleClient) > 0 && googleClient[0] != nil {
		oauthClient = googleClient[0]
	} else {
		oauthClient = auth.NewGoogleOAuthClient(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURL)
	}

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if pinger != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := pinger.Ping(ctx); err != nil {
				writeError(w, http.StatusServiceUnavailable, "db_unavailable", "Database tidak terjangkau.")
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"status":  "ok",
			"service": "serambi-pos",
		})
	})

	r.Route("/api/v1", func(api chi.Router) {
		api.Get("/auth/providers", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]bool{
				"saas_mode":      cfg.SaasMode,
				"google_enabled": oauthClient.Enabled(),
			})
		})

		api.Get("/auth/google/start", func(w http.ResponseWriter, r *http.Request) {
			if !oauthClient.Enabled() {
				writeError(w, http.StatusNotImplemented, "google_not_configured", "Google OAuth belum dikonfigurasi di server.")
				return
			}
			state, _, err := auth.GenerateSessionToken()
			if err != nil {
				writeError(w, http.StatusInternalServerError, "oauth_state_error", "Gagal memulai login Google.")
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name:     oauthStateCookieName,
				Value:    state,
				Path:     "/",
				MaxAge:   600,
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
				Secure:   cfg.IsProduction() || r.TLS != nil,
			})
			http.Redirect(w, r, oauthClient.BuildAuthURL(state), http.StatusFound)
		})

		api.Get("/auth/google/callback", func(w http.ResponseWriter, r *http.Request) {
			if !oauthClient.Enabled() {
				writeError(w, http.StatusNotImplemented, "google_not_configured", "Google OAuth belum dikonfigurasi.")
				return
			}
			stateCookie, err := r.Cookie(oauthStateCookieName)
			queryState := strings.TrimSpace(r.URL.Query().Get("state"))
			if err != nil || stateCookie.Value == "" || stateCookie.Value != queryState {
				writeError(w, http.StatusForbidden, "invalid_oauth_state", "State OAuth tidak valid atau kedaluwarsa.")
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name:     oauthStateCookieName,
				Value:    "",
				Path:     "/",
				MaxAge:   -1,
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
				Secure:   cfg.IsProduction() || r.TLS != nil,
			})

			profile, err := oauthClient.ExchangeAndFetchProfile(r.Context(), r.URL.Query().Get("code"))
			if err != nil {
				writeError(w, http.StatusUnauthorized, "google_exchange_failed", err.Error())
				return
			}

			res, err := authSvc.LoginOrRegisterWithGoogle(r.Context(), profile, cfg.SaasMode, r.UserAgent(), ExtractClientIP(r))
			if err != nil {
				switch {
				case errors.Is(err, auth.ErrRegistrationClosed):
					writeError(w, http.StatusForbidden, "registration_disabled", err.Error())
				case errors.Is(err, auth.ErrUserInactive):
					writeError(w, http.StatusUnauthorized, "user_inactive", err.Error())
				default:
					writeError(w, http.StatusInternalServerError, "google_login_failed", "Gagal memproses akun Google.")
				}
				return
			}
			auth.SetSessionCookie(w, res.RawToken, res.ExpiresAt, cfg.IsProduction() || r.TLS != nil)
			http.Redirect(w, r, "/prototype.html?mode=api", http.StatusFound)
		})

		api.Get("/auth/staff-roster", func(w http.ResponseWriter, r *http.Request) {
			slug := strings.TrimSpace(r.URL.Query().Get("tenant_slug"))
			storeName, roster, err := authSvc.ListPublicStaffRoster(r.Context(), slug)
			if err != nil {
				if errors.Is(err, auth.ErrStaffNotFound) {
					writeError(w, http.StatusNotFound, "tenant_not_found", "Kode toko tidak ditemukan.")
					return
				}
				writeError(w, http.StatusBadRequest, "roster_error", err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"store_name": storeName,
				"staff":      roster,
			})
		})

		api.Post("/auth/register", func(w http.ResponseWriter, r *http.Request) {
			if !cfg.SaasMode {
				writeError(w, http.StatusForbidden, "registration_disabled", "Registrasi mandiri hanya aktif pada SAAS_MODE=true.")
				return
			}
			var body auth.RegisterInput
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
				writeError(w, http.StatusBadRequest, "bad_json", "Format JSON tidak valid.")
				return
			}
			body.UserAgent = r.UserAgent()
			body.IPAddress = ExtractClientIP(r)

			res, err := authSvc.RegisterTenantOwner(r.Context(), body)
			if err != nil {
				switch {
				case errors.Is(err, auth.ErrEmailTaken):
					writeError(w, http.StatusConflict, "email_taken", err.Error())
				default:
					writeError(w, http.StatusBadRequest, "register_failed", err.Error())
				}
				return
			}
			auth.SetSessionCookie(w, res.RawToken, res.ExpiresAt, cfg.IsProduction() || r.TLS != nil)
			writeJSON(w, http.StatusCreated, res)
		})

		api.Post("/auth/login", func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Email    string `json:"email"`
				Password string `json:"password"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
				writeError(w, http.StatusBadRequest, "bad_json", "Format JSON tidak valid.")
				return
			}
			clientIP := ExtractClientIP(r)
			rateKey := clientIP + "|" + strings.ToLower(strings.TrimSpace(body.Email))
			if !loginLimiter.Allow(rateKey, time.Now()) {
				writeError(w, http.StatusTooManyRequests, "rate_limited", "Terlalu banyak percobaan login. Tunggu beberapa menit.")
				return
			}

			res, err := authSvc.Login(r.Context(), body.Email, body.Password, r.UserAgent(), clientIP)
			if err != nil {
				switch {
				case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrUserInactive):
					writeError(w, http.StatusUnauthorized, "invalid_credentials", err.Error())
				default:
					writeError(w, http.StatusInternalServerError, "login_failed", "Gagal memproses login.")
				}
				return
			}
			auth.SetSessionCookie(w, res.RawToken, res.ExpiresAt, cfg.IsProduction() || r.TLS != nil)
			writeJSON(w, http.StatusOK, res)
		})

		api.Post("/auth/login-pin", func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				TenantSlug string `json:"tenant_slug"`
				Username   string `json:"username"`
				PIN        string `json:"pin"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&body); err != nil {
				writeError(w, http.StatusBadRequest, "bad_json", "Format JSON tidak valid.")
				return
			}
			clientIP := ExtractClientIP(r)
			rateKey := clientIP + "|pin|" + strings.ToLower(strings.TrimSpace(body.TenantSlug+":"+body.Username))
			if !loginLimiter.Allow(rateKey, time.Now()) {
				writeError(w, http.StatusTooManyRequests, "rate_limited", "Terlalu banyak percobaan PIN. Tunggu beberapa menit.")
				return
			}

			res, err := authSvc.LoginStaffPIN(r.Context(), body.TenantSlug, body.Username, body.PIN, r.UserAgent(), clientIP)
			if err != nil {
				switch {
				case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrUserInactive):
					writeError(w, http.StatusUnauthorized, "invalid_pin", err.Error())
				default:
					writeError(w, http.StatusInternalServerError, "login_pin_failed", "Gagal memproses login PIN.")
				}
				return
			}
			auth.SetSessionCookie(w, res.RawToken, res.ExpiresAt, cfg.IsProduction() || r.TLS != nil)
			writeJSON(w, http.StatusOK, res)
		})

		api.Post("/auth/logout", func(w http.ResponseWriter, r *http.Request) {
			if c, err := r.Cookie(auth.SessionCookieName); err == nil && c.Value != "" {
				_ = authSvc.Logout(r.Context(), c.Value)
			}
			auth.ClearSessionCookie(w, cfg.IsProduction() || r.TLS != nil)
			writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
		})

		api.Group(func(authed chi.Router) {
			authed.Use(TenantAuthMiddleware(authSvc))

			authed.Get("/auth/me", func(w http.ResponseWriter, r *http.Request) {
				p, _ := PrincipalFromContext(r.Context())
				writeJSON(w, http.StatusOK, map[string]any{"user": p})
			})

			authed.With(StaffAccessMiddleware(authSvc)).Get("/settings", func(w http.ResponseWriter, r *http.Request) {
				p, _ := PrincipalFromContext(r.Context())
				settings, err := authSvc.GetTenantSettings(r.Context(), p.TenantID)
				if err != nil {
					writeError(w, http.StatusInternalServerError, "settings_error", "Gagal membaca pengaturan toko.")
					return
				}
				writeJSON(w, http.StatusOK, settings)
			})

			authed.With(RequireRole("OWNER", "MANAGER")).Route("/staff", func(sr chi.Router) {
				sr.Get("/", func(w http.ResponseWriter, r *http.Request) {
					p, _ := PrincipalFromContext(r.Context())
					items, err := authSvc.ListTenantStaff(r.Context(), p.TenantID)
					if err != nil {
						writeError(w, http.StatusInternalServerError, "staff_list_error", "Gagal memuat daftar kasir.")
						return
					}
					writeJSON(w, http.StatusOK, map[string]any{"staff": items})
				})

				sr.Post("/", func(w http.ResponseWriter, r *http.Request) {
					p, _ := PrincipalFromContext(r.Context())
					var body auth.CreateStaffInput
					if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&body); err != nil {
						writeError(w, http.StatusBadRequest, "bad_json", "Format JSON tidak valid.")
						return
					}
					created, err := authSvc.CreateStaff(r.Context(), p.TenantID, body)
					if err != nil {
						if errors.Is(err, auth.ErrUsernameTaken) {
							writeError(w, http.StatusConflict, "username_taken", err.Error())
							return
						}
						writeError(w, http.StatusBadRequest, "create_staff_failed", err.Error())
						return
					}
					writeJSON(w, http.StatusCreated, created)
				})

				sr.Patch("/{id}", func(w http.ResponseWriter, r *http.Request) {
					p, _ := PrincipalFromContext(r.Context())
					var staffID pgtype.UUID
					if err := staffID.Scan(chi.URLParam(r, "id")); err != nil {
						writeError(w, http.StatusBadRequest, "invalid_id", "ID kasir tidak valid.")
						return
					}
					var body auth.UpdateStaffInput
					if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&body); err != nil {
						writeError(w, http.StatusBadRequest, "bad_json", "Format JSON tidak valid.")
						return
					}
					updated, err := authSvc.UpdateStaff(r.Context(), p.TenantID, staffID, body)
					if err != nil {
						if errors.Is(err, auth.ErrStaffNotFound) {
							writeError(w, http.StatusNotFound, "staff_not_found", err.Error())
							return
						}
						writeError(w, http.StatusBadRequest, "update_staff_failed", err.Error())
						return
					}
					writeJSON(w, http.StatusOK, updated)
				})
			})
		})
	})

	if staticFS != nil {
		fileServer := http.FileServerFS(staticFS)
		r.Handle("/*", fileServer)
	}

	return r
}
