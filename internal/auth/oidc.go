package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// OIDCConfig comes from OIDC_* environment variables. Works with any compliant
// provider (Google, Microsoft, Okta, Keycloak) — on-prem installs point ISSUER
// at the customer's Keycloak realm.
type OIDCConfig struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURL  string // e.g. https://console.example.com/auth/oidc/callback
	// ConsoleURL is where the browser lands after a successful login.
	ConsoleURL string
	// IDPHints are broker identities the login screen may deep-link to via
	// ?idp= (forwarded as Keycloak's kc_idp_hint), e.g. ["google", "github"].
	IDPHints []string
}

// stateCookie carries the CSRF state + nonce between the login redirect and the
// callback; short-lived and HttpOnly.
const stateCookie = "cdp_oidc_state"

// OIDC handles the authorization-code flow and maps verified emails to existing
// operator or tenant-user accounts (SSO authenticates existing accounts; it does
// not auto-provision — that policy is a follow-up).
type OIDC struct {
	verifier  *oidc.IDTokenVerifier
	oauth     oauth2.Config
	operators *Service
	tenants   *TenantService
	console   string
	idpHints  map[string]bool
}

// NewOIDC discovers the issuer's endpoints and builds the flow.
func NewOIDC(ctx context.Context, cfg OIDCConfig, operators *Service, tenants *TenantService) (*OIDC, error) {
	if cfg.Issuer == "" || cfg.ClientID == "" || cfg.RedirectURL == "" {
		return nil, errors.New("OIDC needs OIDC_ISSUER, OIDC_CLIENT_ID, and OIDC_REDIRECT_URL")
	}
	provider, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery: %w", err)
	}
	return &OIDC{
		verifier: provider.Verifier(&oidc.Config{ClientID: cfg.ClientID}),
		oauth: oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.RedirectURL,
			Endpoint:     provider.Endpoint(),
			Scopes:       []string{oidc.ScopeOpenID, "email"},
		},
		operators: operators,
		tenants:   tenants,
		console:   cfg.ConsoleURL,
		idpHints:  toSet(cfg.IDPHints),
	}, nil
}

func toSet(vals []string) map[string]bool {
	set := make(map[string]bool, len(vals))
	for _, v := range vals {
		if v != "" {
			set[v] = true
		}
	}
	return set
}

// LoginHandler starts the flow: it stores a random state/nonce and redirects
// to the provider's authorization endpoint. An optional ?idp= parameter
// (allow-listed via OIDCConfig.IDPHints) is forwarded as kc_idp_hint so a
// Keycloak broker skips its chooser and goes straight to Google/GitHub/… —
// this powers the login screen's "Continue with Google" buttons.
func (o *OIDC) LoginHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state, err := randToken()
		if err != nil {
			http.Error(w, "state error", http.StatusInternalServerError)
			return
		}
		nonce, err := randToken()
		if err != nil {
			http.Error(w, "nonce error", http.StatusInternalServerError)
			return
		}
		//nolint:gosec // Secure set under TLS; local dev is plain HTTP
		http.SetCookie(w, &http.Cookie{
			Name:     stateCookie,
			Value:    state + ":" + nonce,
			Path:     "/auth/oidc",
			MaxAge:   int((10 * time.Minute).Seconds()),
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   r.TLS != nil,
		})
		opts := []oauth2.AuthCodeOption{oidc.Nonce(nonce)}
		if idp := r.URL.Query().Get("idp"); idp != "" && o.idpHints[idp] {
			opts = append(opts, oauth2.SetAuthURLParam("kc_idp_hint", idp))
		}
		// The redirect target is always the configured issuer's auth endpoint;
		// the only user input is the allow-listed idp value, URL-encoded as a
		// query parameter — not an open redirect.
		//nolint:gosec // G710: destination host is fixed by config
		http.Redirect(w, r, o.oauth.AuthCodeURL(state, opts...), http.StatusFound)
	})
}

// CallbackHandler completes the flow: verify state, exchange the code, verify the
// ID token + nonce, and issue a session for the matching account.
func (o *OIDC) CallbackHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(stateCookie)
		if err != nil {
			http.Error(w, "missing state", http.StatusBadRequest)
			return
		}
		wantState, nonce, ok := splitState(cookie.Value)
		if !ok || r.URL.Query().Get("state") != wantState {
			http.Error(w, "state mismatch", http.StatusBadRequest)
			return
		}

		oauthToken, err := o.oauth.Exchange(r.Context(), r.URL.Query().Get("code"))
		if err != nil {
			http.Error(w, "code exchange failed", http.StatusBadGateway)
			return
		}
		rawID, ok := oauthToken.Extra("id_token").(string)
		if !ok {
			http.Error(w, "no id_token in response", http.StatusBadGateway)
			return
		}
		idToken, err := o.verifier.Verify(r.Context(), rawID)
		if err != nil {
			http.Error(w, "id token verification failed", http.StatusUnauthorized)
			return
		}
		if idToken.Nonce != nonce {
			http.Error(w, "nonce mismatch", http.StatusUnauthorized)
			return
		}
		var claims struct {
			Email         string `json:"email"`
			EmailVerified bool   `json:"email_verified"`
		}
		if err := idToken.Claims(&claims); err != nil || claims.Email == "" {
			http.Error(w, "no email claim", http.StatusUnauthorized)
			return
		}

		// Match an existing account: operator first, then tenant user.
		if token, _, err := o.operators.SSOLogin(r.Context(), claims.Email); err == nil {
			setSessionCookie(w, r, token, SessionTTL)
			o.finish(w, r)
			return
		}
		if token, _, err := o.tenants.SSOLogin(r.Context(), claims.Email); err == nil {
			setTenantCookie(w, r, token, SessionTTL)
			o.finish(w, r)
			return
		}
		slog.Warn("oidc login for unknown account", "email", claims.Email)
		http.Error(w, "no CDP account for "+claims.Email+" — ask an admin to invite you", http.StatusForbidden)
	})
}

// finish clears the state cookie and redirects to the console.
func (o *OIDC) finish(w http.ResponseWriter, r *http.Request) {
	//nolint:gosec // clearing cookie; attributes match the setter
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Path: "/auth/oidc", MaxAge: -1, HttpOnly: true})
	dest := o.console
	if dest == "" {
		dest = "/"
	}
	http.Redirect(w, r, dest, http.StatusFound)
}

func randToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func splitState(v string) (state, nonce string, ok bool) {
	for i := 0; i < len(v); i++ {
		if v[i] == ':' {
			return v[:i], v[i+1:], true
		}
	}
	return "", "", false
}
