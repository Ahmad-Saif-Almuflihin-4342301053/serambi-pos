package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultGoogleAuthURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	defaultGoogleTokenURL    = "https://oauth2.googleapis.com/token"
	defaultGoogleUserInfoURL = "https://openidconnect.googleapis.com/v1/userinfo"
)

// GoogleUserProfile holds verified OpenID fields returned by Google's UserInfo endpoint.
type GoogleUserProfile struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
}

// GoogleOAuthClient performs standard-library OAuth2 code exchange with Google.
type GoogleOAuthClient struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
	AuthURL      string
	TokenURL     string
	UserInfoURL  string
	HTTPClient   *http.Client
}

// NewGoogleOAuthClient builds a GoogleOAuthClient with official endpoints and a bounded timeout.
func NewGoogleOAuthClient(clientID, clientSecret, redirectURL string) *GoogleOAuthClient {
	return &GoogleOAuthClient{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		AuthURL:      defaultGoogleAuthURL,
		TokenURL:     defaultGoogleTokenURL,
		UserInfoURL:  defaultGoogleUserInfoURL,
		HTTPClient:   &http.Client{Timeout: 8 * time.Second},
	}
}

// Enabled reports whether all required OAuth settings are configured.
func (g *GoogleOAuthClient) Enabled() bool {
	return g != nil && g.ClientID != "" && g.ClientSecret != "" && g.RedirectURL != ""
}

// BuildAuthURL constructs the Google OAuth consent redirect URL with CSRF state.
func (g *GoogleOAuthClient) BuildAuthURL(state string) string {
	authURL := g.AuthURL
	if authURL == "" {
		authURL = defaultGoogleAuthURL
	}
	v := url.Values{}
	v.Set("client_id", g.ClientID)
	v.Set("redirect_uri", g.RedirectURL)
	v.Set("response_type", "code")
	v.Set("scope", "openid email profile")
	v.Set("state", state)
	v.Set("prompt", "select_account")
	return authURL + "?" + v.Encode()
}

// ExchangeAndFetchProfile exchanges an authorization code and reads the verified Google profile.
func (g *GoogleOAuthClient) ExchangeAndFetchProfile(ctx context.Context, code string) (GoogleUserProfile, error) {
	if !g.Enabled() {
		return GoogleUserProfile{}, errors.New("google oauth belum dikonfigurasi")
	}
	if strings.TrimSpace(code) == "" {
		return GoogleUserProfile{}, errors.New("kode otorisasi Google kosong")
	}

	client := g.resolveHTTPClient()
	tokenURL := googleOrDefault(g.TokenURL, defaultGoogleTokenURL)
	userInfoURL := googleOrDefault(g.UserInfoURL, defaultGoogleUserInfoURL)

	accessToken, err := g.exchangeAccessToken(ctx, client, tokenURL, code)
	if err != nil {
		return GoogleUserProfile{}, err
	}
	body, err := g.fetchUserInfo(ctx, client, userInfoURL, accessToken)
	if err != nil {
		return GoogleUserProfile{}, err
	}
	return parseGoogleUserProfile(body)
}

// googleOrDefault returns value when non-empty, otherwise the fallback endpoint.
func googleOrDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// resolveHTTPClient returns the configured client or a bounded-timeout default.
func (g *GoogleOAuthClient) resolveHTTPClient() *http.Client {
	if g.HTTPClient != nil {
		return g.HTTPClient
	}
	return &http.Client{Timeout: 8 * time.Second}
}

// exchangeAccessToken posts the authorization code and returns Google's access token.
func (g *GoogleOAuthClient) exchangeAccessToken(ctx context.Context, client *http.Client, tokenURL, code string) (string, error) {
	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", g.ClientID)
	form.Set("client_secret", g.ClientSecret)
	form.Set("redirect_uri", g.RedirectURL)
	form.Set("grant_type", "authorization_code")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("build token req: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("google token exchange: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("google token exchange HTTP %d", resp.StatusCode)
	}

	var tokenPayload struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &tokenPayload); err != nil || tokenPayload.AccessToken == "" {
		return "", errors.New("access token Google tidak valid")
	}
	return tokenPayload.AccessToken, nil
}

// fetchUserInfo calls Google's UserInfo endpoint with the access token.
func (g *GoogleOAuthClient) fetchUserInfo(ctx context.Context, client *http.Client, userInfoURL, accessToken string) ([]byte, error) {
	uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build userinfo req: %w", err)
	}
	uReq.Header.Set("Authorization", "Bearer "+accessToken)

	uResp, err := client.Do(uReq)
	if err != nil {
		return nil, fmt.Errorf("google userinfo: %w", err)
	}
	defer uResp.Body.Close()

	uBody, _ := io.ReadAll(io.LimitReader(uResp.Body, 64*1024))
	if uResp.StatusCode < 200 || uResp.StatusCode >= 300 {
		return nil, fmt.Errorf("google userinfo HTTP %d", uResp.StatusCode)
	}
	return uBody, nil
}

// parseGoogleUserProfile decodes the UserInfo body and requires a verified email.
func parseGoogleUserProfile(body []byte) (GoogleUserProfile, error) {
	var profile GoogleUserProfile
	if err := json.Unmarshal(body, &profile); err != nil {
		return GoogleUserProfile{}, fmt.Errorf("decode google userinfo: %w", err)
	}
	if profile.Sub == "" || profile.Email == "" || !profile.EmailVerified {
		return GoogleUserProfile{}, errors.New("akun Google tidak memiliki email terverifikasi")
	}
	return profile, nil
}
