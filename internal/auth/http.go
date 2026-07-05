package auth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// setSessionCookie writes (or clears, with maxAge < 0) the session cookie.
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge time.Duration) {
	//nolint:gosec // Secure is set whenever the request came over TLS; local k3d dev is plain HTTP
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// LoginHandler handles POST /auth/login {email, password} and sets the cookie.
func (s *Service) LoginHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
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
		token, op, err := s.Login(r.Context(), body.Email, body.Password)
		if errors.Is(err, ErrUnauthenticated) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid email or password"})
			return
		}
		if err != nil {
			slog.Error("login failed", "err", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "login failed"})
			return
		}
		setSessionCookie(w, r, token, SessionTTL)
		writeJSON(w, http.StatusOK, map[string]string{"email": op.Email, "role": op.Role})
	})
}

// LogoutHandler revokes the session and clears the cookie.
func (s *Service) LogoutHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(CookieName); err == nil {
			if err := s.Logout(r.Context(), c.Value); err != nil {
				slog.Error("logout failed", "err", err)
			}
		}
		setSessionCookie(w, r, "", -1)
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}

// MeHandler reports the logged-in operator, or 401.
func (s *Service) MeHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		op, err := s.authenticateRequest(r)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"email": op.Email, "role": op.Role})
	})
}

// Middleware rejects requests without a valid session. Connect clients surface
// the 401 as CodeUnauthenticated; EventSource fails and the console re-logins.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.authenticateRequest(r); err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// authenticateRequest resolves the session cookie to its operator.
func (s *Service) authenticateRequest(r *http.Request) (dbgen.Operator, error) {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return dbgen.Operator{}, ErrUnauthenticated
	}
	return s.Authenticate(r.Context(), c.Value)
}
