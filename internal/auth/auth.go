// Package auth authenticates console operators: bcrypt-verified logins issue
// opaque session tokens (stored hashed) carried in an HttpOnly cookie. Ingestion
// API keys are a separate mechanism (internal/apikey); this guards the admin
// surfaces only.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// SessionTTL is how long a login lasts.
const SessionTTL = 7 * 24 * time.Hour

// CookieName carries the session token in the browser.
const CookieName = "cdp_session"

// ErrUnauthenticated covers bad credentials and missing/expired sessions alike,
// so callers cannot distinguish "wrong password" from "no such account".
var ErrUnauthenticated = errors.New("unauthenticated")

// Service issues and validates operator sessions.
type Service struct {
	q *dbgen.Queries
}

// New builds the service over the control-plane pool.
func New(pool *pgxpool.Pool) *Service {
	return &Service{q: dbgen.New(pool)}
}

// Bootstrap ensures at least one operator exists, creating email/password when
// the table is empty. Returns whether an operator was created.
func (s *Service) Bootstrap(ctx context.Context, email, password string) (bool, error) {
	n, err := s.q.CountOperators(ctx)
	if err != nil {
		return false, fmt.Errorf("count operators: %w", err)
	}
	if n > 0 {
		return false, nil
	}
	if email == "" || password == "" {
		return false, errors.New("no operators exist and ADMIN_EMAIL/ADMIN_PASSWORD are not set")
	}
	if _, err := s.CreateOperator(ctx, email, password); err != nil {
		return false, err
	}
	return true, nil
}

// CreateOperator adds a console operator with a bcrypt-hashed password.
func (s *Service) CreateOperator(ctx context.Context, email, password string) (dbgen.Operator, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return dbgen.Operator{}, fmt.Errorf("hash password: %w", err)
	}
	op, err := s.q.CreateOperator(ctx, dbgen.CreateOperatorParams{
		Email:        email,
		PasswordHash: string(hash),
		Role:         "admin",
	})
	if err != nil {
		return dbgen.Operator{}, fmt.Errorf("create operator: %w", err)
	}
	return op, nil
}

// newToken mints an opaque session token and its storage hash.
func newToken() (token string, hash []byte, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("token entropy: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	return token, sum[:], nil
}

// tokenHash hashes a presented token for lookup.
func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Login verifies the credentials and issues a session token.
func (s *Service) Login(ctx context.Context, email, password string) (string, dbgen.Operator, error) {
	op, err := s.q.GetOperatorByEmail(ctx, email)
	if err != nil {
		// Burn comparable time so missing accounts are not detectable by latency.
		_ = bcrypt.CompareHashAndPassword(
			[]byte("$2a$10$0000000000000000000000000000000000000000000000000000mm"), []byte(password),
		)
		return "", dbgen.Operator{}, ErrUnauthenticated
	}
	if bcrypt.CompareHashAndPassword([]byte(op.PasswordHash), []byte(password)) != nil {
		return "", dbgen.Operator{}, ErrUnauthenticated
	}

	token, hash, err := newToken()
	if err != nil {
		return "", dbgen.Operator{}, err
	}
	if err := s.q.CreateSession(ctx, dbgen.CreateSessionParams{
		TokenHash:  hash,
		OperatorID: op.ID,
		ExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(SessionTTL), Valid: true},
	}); err != nil {
		return "", dbgen.Operator{}, fmt.Errorf("create session: %w", err)
	}
	// Opportunistic cleanup keeps the sessions table from growing unbounded.
	_ = s.q.DeleteExpiredSessions(ctx)
	return token, op, nil
}

// SSOLogin issues a session for an operator identified by a verified SSO email,
// with no password. ErrUnauthenticated when no operator has that email.
func (s *Service) SSOLogin(ctx context.Context, email string) (string, dbgen.Operator, error) {
	op, err := s.q.GetOperatorByEmail(ctx, email)
	if err != nil {
		return "", dbgen.Operator{}, ErrUnauthenticated
	}
	token, hash, err := newToken()
	if err != nil {
		return "", dbgen.Operator{}, err
	}
	if err := s.q.CreateSession(ctx, dbgen.CreateSessionParams{
		TokenHash:  hash,
		OperatorID: op.ID,
		ExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(SessionTTL), Valid: true},
	}); err != nil {
		return "", dbgen.Operator{}, fmt.Errorf("create session: %w", err)
	}
	return token, op, nil
}

// Authenticate resolves a session token to its operator.
func (s *Service) Authenticate(ctx context.Context, token string) (dbgen.Operator, error) {
	if token == "" {
		return dbgen.Operator{}, ErrUnauthenticated
	}
	hash := sha256.Sum256([]byte(token))
	op, err := s.q.GetSessionOperator(ctx, hash[:])
	if err != nil {
		return dbgen.Operator{}, ErrUnauthenticated
	}
	return op, nil
}

// Logout revokes the session token.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	hash := sha256.Sum256([]byte(token))
	return s.q.DeleteSession(ctx, hash[:])
}
