package controlplane

import (
	"context"
	"log/slog"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mbehnasr/customer-data-platform/internal/auth"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// mutationVerbs are the RPC name prefixes that change state and are worth
// auditing. Read RPCs (List/Get/Funnel/Retention) are not recorded.
var mutationVerbs = []string{"Create", "Delete", "Set", "Update", "Evaluate", "Test", "Signup", "Invite"}

// AuditInterceptor records a row in audit_log after each successful mutating RPC.
// It never logs request bodies (which may contain provider secrets) — only the
// action, the acting principal, and a best-effort entity name.
func AuditInterceptor(pool *pgxpool.Pool) connect.UnaryInterceptorFunc {
	q := dbgen.New(pool)
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			resp, err := next(ctx, req)
			if err != nil {
				return resp, err
			}
			procedure := req.Spec().Procedure
			if !isMutation(procedure) {
				return resp, err
			}
			p, ok := auth.PrincipalFromContext(ctx)
			if !ok {
				return resp, err
			}

			var tenantID pgtype.UUID
			if p.Kind == auth.KindTenantUser {
				tenantID = pgtype.UUID{Bytes: p.TenantID, Valid: true}
			} else if m, ok := req.Any().(interface{ GetTenantId() string }); ok {
				if id, perr := uuid.Parse(m.GetTenantId()); perr == nil {
					tenantID = pgtype.UUID{Bytes: id, Valid: true}
				}
			}

			entity := ""
			if m, ok := req.Any().(interface{ GetName() string }); ok {
				entity = m.GetName()
			}

			if aerr := q.InsertAuditLog(ctx, dbgen.InsertAuditLogParams{
				TenantID:  tenantID,
				ActorKind: string(p.Kind),
				Actor:     p.Email,
				Action:    auditAction(procedure),
				Entity:    entity,
				Detail:    []byte("{}"),
			}); aerr != nil {
				// Auditing must never fail the request it records.
				slog.Error("audit log write failed", "action", auditAction(procedure), "err", aerr)
			}
			return resp, err
		}
	}
}

// isMutation reports whether the procedure's method name starts with a mutation verb.
func isMutation(procedure string) bool {
	method := procedure[strings.LastIndex(procedure, "/")+1:]
	for _, v := range mutationVerbs {
		if strings.HasPrefix(method, v) {
			return true
		}
	}
	return false
}

// auditAction turns "/cdp.campaign.v1.CampaignService/CreateCampaign" into
// "campaign.create".
func auditAction(procedure string) string {
	method := procedure[strings.LastIndex(procedure, "/")+1:]
	// Split the leading verb from the rest: CreateCampaign -> Create, Campaign.
	for _, v := range mutationVerbs {
		if rest, ok := strings.CutPrefix(method, v); ok && rest != "" {
			return strings.ToLower(rest) + "." + strings.ToLower(v)
		}
	}
	return strings.ToLower(method)
}
