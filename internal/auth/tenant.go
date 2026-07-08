package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/mbehnasr/customer-data-platform/internal/apikey"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// TenantCookieName carries a tenant-user session; distinct from the operator
// cookie so one browser can hold both without collision.
const TenantCookieName = "cdp_tenant_session"

// TenantService authenticates customers' own logins (self-serve workspaces) and
// handles signup: tenant + owner user + default source + first API key in one tx.
type TenantService struct {
	pool *pgxpool.Pool
	q    *dbgen.Queries
}

// NewTenantService builds the service over the control-plane pool.
func NewTenantService(pool *pgxpool.Pool) *TenantService {
	return &TenantService{pool: pool, q: dbgen.New(pool)}
}

// SignupResult is everything the new workspace needs to start; APIKeySecret is
// shown exactly once.
type SignupResult struct {
	Tenant       dbgen.Tenant
	User         dbgen.TenantUser
	Source       dbgen.Source
	APIKeySecret string
	Token        string // session token: signup logs the owner in
}

var slugStrip = regexp.MustCompile(`[^a-z0-9]+`)

// slugify turns a company name into a URL-safe slug.
func slugify(name string) string {
	s := slugStrip.ReplaceAllString(strings.ToLower(name), "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "workspace"
	}
	if len(s) > 40 {
		s = s[:40]
	}
	return s
}

// Signup creates the workspace atomically and returns an authenticated session.
func (s *TenantService) Signup(ctx context.Context, company, email, password string) (SignupResult, error) {
	if company == "" || email == "" || len(password) < 8 {
		return SignupResult{}, errors.New("company, email, and a password of at least 8 characters are required")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return SignupResult{}, fmt.Errorf("hash password: %w", err)
	}
	gen, err := apikey.Generate()
	if err != nil {
		return SignupResult{}, fmt.Errorf("generate api key: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SignupResult{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	qtx := s.q.WithTx(tx)

	// Slug conflicts get a short random suffix instead of failing the signup.
	var tenant dbgen.Tenant
	slug := slugify(company)
	for attempt := 0; ; attempt++ {
		tenant, err = qtx.CreateTenant(ctx, dbgen.CreateTenantParams{
			Name: company,
			Slug: slug,
			Plan: "free",
		})
		if err == nil {
			break
		}
		if attempt >= 2 {
			return SignupResult{}, fmt.Errorf("create tenant: %w", err)
		}
		slug = slugify(company) + "-" + uuid.NewString()[:6]
	}
	if err := qtx.SetTenantSignupSource(ctx, dbgen.SetTenantSignupSourceParams{
		ID:           tenant.ID,
		SignupSource: "self-serve",
	}); err != nil {
		return SignupResult{}, fmt.Errorf("mark signup source: %w", err)
	}

	user, err := qtx.CreateTenantUser(ctx, dbgen.CreateTenantUserParams{
		TenantID:     tenant.ID,
		Email:        email,
		PasswordHash: string(hash),
		Role:         "owner",
	})
	if err != nil {
		// Unique email violation lands here; keep the message account-agnostic.
		return SignupResult{}, fmt.Errorf("create user: %w", err)
	}

	source, err := qtx.CreateSource(ctx, dbgen.CreateSourceParams{
		TenantID: tenant.ID,
		Name:     "web",
		Kind:     "web",
	})
	if err != nil {
		return SignupResult{}, fmt.Errorf("create default source: %w", err)
	}
	if _, err := qtx.CreateAPIKey(ctx, dbgen.CreateAPIKeyParams{
		TenantID:   tenant.ID,
		SourceID:   source.ID,
		Prefix:     gen.Prefix,
		SecretHash: gen.SecretHash,
	}); err != nil {
		return SignupResult{}, fmt.Errorf("create api key: %w", err)
	}

	token, thash, err := newToken()
	if err != nil {
		return SignupResult{}, err
	}
	if err := qtx.CreateTenantSession(ctx, dbgen.CreateTenantSessionParams{
		TokenHash:    thash,
		TenantUserID: user.ID,
		ExpiresAt:    pgtype.Timestamptz{Time: time.Now().Add(SessionTTL), Valid: true},
	}); err != nil {
		return SignupResult{}, fmt.Errorf("create session: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return SignupResult{}, err
	}
	return SignupResult{Tenant: tenant, User: user, Source: source, APIKeySecret: gen.Full, Token: token}, nil
}

// Login verifies tenant-user credentials and issues a session token.
func (s *TenantService) Login(ctx context.Context, email, password string) (string, dbgen.TenantUser, error) {
	u, err := s.q.GetTenantUserByEmail(ctx, email)
	if err != nil {
		_ = bcrypt.CompareHashAndPassword(
			[]byte("$2a$10$0000000000000000000000000000000000000000000000000000mm"), []byte(password),
		)
		return "", dbgen.TenantUser{}, ErrUnauthenticated
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return "", dbgen.TenantUser{}, ErrUnauthenticated
	}
	token, hash, err := newToken()
	if err != nil {
		return "", dbgen.TenantUser{}, err
	}
	if err := s.q.CreateTenantSession(ctx, dbgen.CreateTenantSessionParams{
		TokenHash:    hash,
		TenantUserID: u.ID,
		ExpiresAt:    pgtype.Timestamptz{Time: time.Now().Add(SessionTTL), Valid: true},
	}); err != nil {
		return "", dbgen.TenantUser{}, fmt.Errorf("create session: %w", err)
	}
	_ = s.q.DeleteExpiredTenantSessions(ctx)
	return token, u, nil
}

// SSOLogin issues a session for a tenant user identified by a verified SSO
// email, with no password. ErrUnauthenticated when no tenant user has that email.
func (s *TenantService) SSOLogin(ctx context.Context, email string) (string, dbgen.TenantUser, error) {
	u, err := s.q.GetTenantUserByEmail(ctx, email)
	if err != nil {
		return "", dbgen.TenantUser{}, ErrUnauthenticated
	}
	token, hash, err := newToken()
	if err != nil {
		return "", dbgen.TenantUser{}, err
	}
	if err := s.q.CreateTenantSession(ctx, dbgen.CreateTenantSessionParams{
		TokenHash:    hash,
		TenantUserID: u.ID,
		ExpiresAt:    pgtype.Timestamptz{Time: time.Now().Add(SessionTTL), Valid: true},
	}); err != nil {
		return "", dbgen.TenantUser{}, fmt.Errorf("create session: %w", err)
	}
	return token, u, nil
}

// Authenticate resolves a tenant session token to its user.
func (s *TenantService) Authenticate(ctx context.Context, token string) (dbgen.TenantUser, error) {
	if token == "" {
		return dbgen.TenantUser{}, ErrUnauthenticated
	}
	u, err := s.q.GetTenantSessionUser(ctx, tokenHash(token))
	if err != nil {
		return dbgen.TenantUser{}, ErrUnauthenticated
	}
	return u, nil
}

// Logout revokes the tenant session token.
func (s *TenantService) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.q.DeleteTenantSession(ctx, tokenHash(token))
}
