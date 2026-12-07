package config

import (
	"os"
	"strconv"
	"strings"
)

// Config holds runtime settings loaded from environment variables.
type Config struct {
	Port            string
	AppEnv          string
	DatabaseURL     string
	SaasMode        bool
	TrialDays       int
	StorageDriver      string
	LocalStorageDir    string
	AllowedOrigins     []string
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string
}

// Load reads configuration from environment variables with safe development defaults.
func Load() Config {
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}

	appEnv := strings.TrimSpace(os.Getenv("APP_ENV"))
	if appEnv == "" {
		appEnv = "development"
	}

	saasMode := true
	if raw := strings.TrimSpace(os.Getenv("SAAS_MODE")); raw != "" {
		if b, err := strconv.ParseBool(raw); err == nil {
			saasMode = b
		}
	}

	trialDays := 14
	if raw := strings.TrimSpace(os.Getenv("TRIAL_DAYS")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			trialDays = n
		}
	}

	storageDriver := strings.TrimSpace(os.Getenv("STORAGE_DRIVER"))
	if storageDriver == "" {
		storageDriver = "local"
	}

	localStorageDir := strings.TrimSpace(os.Getenv("LOCAL_STORAGE_DIR"))
	if localStorageDir == "" {
		localStorageDir = "storage/public"
	}

	var origins []string
	if raw := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				origins = append(origins, trimmed)
			}
		}
	}

	return Config{
		Port:            port,
		AppEnv:          appEnv,
		DatabaseURL:     strings.TrimSpace(os.Getenv("DATABASE_URL")),
		SaasMode:        saasMode,
		TrialDays:       trialDays,
		StorageDriver:      storageDriver,
		LocalStorageDir:    localStorageDir,
		AllowedOrigins:     origins,
		GoogleClientID:     strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")),
		GoogleClientSecret: strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")),
		GoogleRedirectURL:  strings.TrimSpace(os.Getenv("GOOGLE_REDIRECT_URL")),
	}
}

// GoogleEnabled reports whether Google OAuth credentials are configured.
func (c Config) GoogleEnabled() bool {
	return c.GoogleClientID != "" && c.GoogleClientSecret != "" && c.GoogleRedirectURL != ""
}

// IsProduction returns true when running in production (e.g. Heroku).
func (c Config) IsProduction() bool {
	return strings.EqualFold(c.AppEnv, "production")
}
