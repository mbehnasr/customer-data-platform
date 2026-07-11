package auth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// Guard authenticates either principal kind — operator or tenant user — and
// exposes the combined middleware and identity endpoints the console uses.
type Guard struct {
	operators *Service
	tenants   *TenantService
	limiter   Limiter // per-IP limiter for login/signup; nil disables limiting
}

// NewGuard combines the operator and tenant services.
func NewGuard(operators *Service, tenants *TenantService) *Guard {
	return &Guard{operators: operators, tenants: tenants}
}

// WithLimiter enables per-IP rate limiting on the credential endpoints.
func (g *Guard) WithLimiter(l Limiter) *Guard {
	g.limiter = l
	return g
}

// rateLimited reports whether the request exceeds the login/signup budget,
// writing a 429 when it does.
func (g *Guard) rateLimited(w http.ResponseWriter, r *http.Request) bool {
	if g.limiter == nil {
		return false
	}
	if g.limiter.Allow(r.Context(), clientIP(r)) {
		return false
	}
	writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many attempts — try again shortly"})
	return true
}

// RateLimit wraps a handler (e.g. the operator login) with the per-IP limiter.
func (g *Guard) RateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g.rateLimited(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// principal resolves the request's cookies to a Principal. Operator sessions
// win when both cookies are present.
func (g *Guard) principal(r *http.Request) (Principal, error) {
	if c, err := r.Cookie(CookieName); err == nil {
		if op, err := g.operators.Authenticate(r.Context(), c.Value); err == nil {
			return Principal{Kind: KindOperator, Email: op.Email, Role: op.Role}, nil
		}
	}
	if c, err := r.Cookie(TenantCookieName); err == nil {
		if u, err := g.tenants.Authenticate(r.Context(), c.Value); err == nil {
			return Principal{Kind: KindTenantUser, Email: u.Email, Role: u.Role, TenantID: u.TenantID}, nil
		}
	}
	return Principal{}, ErrUnauthenticated
}

// Middleware rejects unauthenticated requests and stores the Principal in the
// request context for the tenant-scope interceptor and handlers.
func (g *Guard) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := g.principal(r)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
			return
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}

// ConfigHandler reports public auth config the login screen needs: whether
// OIDC SSO is available and which broker identities (google/github/…) get
// their own login buttons. Unauthenticated by design.
func (g *Guard) ConfigHandler(oidcEnabled bool, idpHints []string) http.Handler {
	if idpHints == nil {
		idpHints = []string{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"oidc": oidcEnabled, "idps": idpHints})
	})
}

// MeHandler reports the logged-in identity: kind, email, role, and — for tenant
// users — their workspace.
func (g *Guard) MeHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := g.principal(r)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
			return
		}
		resp := map[string]string{"kind": string(p.Kind), "email": p.Email, "role": p.Role}
		if p.Kind == KindTenantUser {
			resp["tenantId"] = p.TenantID.String()
			if t, terr := g.tenants.q.GetTenant(r.Context(), p.TenantID); terr == nil {
				resp["tenantName"] = t.Name
				resp["tenantSlug"] = t.Slug
			}
		}
		writeJSON(w, http.StatusOK, resp)
	})
}

// SignupHandler handles POST /auth/signup {company, email, password}: creates
// the workspace, logs the owner in, and returns the one-time API key.
func (g *Guard) SignupHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
			return
		}
		if g.rateLimited(w, r) {
			return
		}
		var body struct {
			Company  string `json:"company"`
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
			return
		}
		res, err := g.tenants.Signup(r.Context(), body.Company, body.Email, body.Password)
		if err != nil {
			slog.Warn("signup rejected", "err", err)
			// Account-agnostic message: do not leak whether the email exists.
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "signup failed — check the fields and try a different email"})
			return
		}
		setTenantCookie(w, r, res.Token, SessionTTL)
		writeJSON(w, http.StatusOK, map[string]string{
			"tenantId":   res.Tenant.ID.String(),
			"tenantName": res.Tenant.Name,
			"tenantSlug": res.Tenant.Slug,
			"email":      res.User.Email,
			"sourceId":   res.Source.ID.String(),
			"apiKey":     res.APIKeySecret, // shown exactly once
		})
	})
}

// TenantLoginHandler handles POST /auth/tenant/login {email, password}.
func (g *Guard) TenantLoginHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
			return
		}
		if g.rateLimited(w, r) {
			return
		}
		var body struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
			return
		}
		token, u, err := g.tenants.Login(r.Context(), body.Email, body.Password)
		if errors.Is(err, ErrUnauthenticated) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid email or password"})
			return
		}
		if err != nil {
			slog.Error("tenant login failed", "err", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "login failed"})
			return
		}
		setTenantCookie(w, r, token, SessionTTL)
		writeJSON(w, http.StatusOK, map[string]string{
			"email": u.Email, "role": u.Role, "tenantId": u.TenantID.String(),
		})
	})
}

// TenantLogoutHandler revokes the tenant session and clears its cookie.
func (g *Guard) TenantLogoutHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(TenantCookieName); err == nil {
			if err := g.tenants.Logout(r.Context(), c.Value); err != nil {
				slog.Error("tenant logout failed", "err", err)
			}
		}
		setTenantCookie(w, r, "", -time.Second)
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}

// setTenantCookie mirrors setSessionCookie for the tenant cookie name.
func setTenantCookie(w http.ResponseWriter, r *http.Request, token string, maxAge time.Duration) {
	//nolint:gosec // Secure is set whenever the request came over TLS; local k3d dev is plain HTTP
	http.SetCookie(w, &http.Cookie{
		Name:     TenantCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
}
