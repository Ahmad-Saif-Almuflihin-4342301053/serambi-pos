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
)

// DBPinger checks database connectivity for /healthz.
type DBPinger interface {
	Ping(ctx context.Context) error
}

// NewRouter builds the main HTTP router with API endpoints and embedded static UI.
func NewRouter(cfg config.Config, pinger DBPinger, authSvc *auth.Service, staticFS fs.FS) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(CSRFOriginMiddleware(cfg.AllowedOrigins))

	loginLimiter := NewLoginRateLimiter(12, 5*time.Minute)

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
		})
	})

	if staticFS != nil {
		fileServer := http.FileServerFS(staticFS)
		r.Handle("/*", fileServer)
	}

	return r
}
