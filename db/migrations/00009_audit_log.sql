-- +goose Up

-- Append-only audit trail of mutating admin actions. tenant_id is NULL for
-- operator-scoped actions that aren't tied to one workspace (e.g. CreateTenant).
-- Rows are never updated or deleted by the application.
CREATE TABLE audit_log (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id  uuid REFERENCES tenants (id) ON DELETE SET NULL,
    actor_kind text NOT NULL,           -- operator | tenant_user
    actor      text NOT NULL,           -- email
    action     text NOT NULL,           -- e.g. campaign.create, segment.delete
    entity     text NOT NULL DEFAULT '', -- affected id/name, when known
    detail     jsonb NOT NULL DEFAULT '{}'::jsonb,
    at         timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_audit_tenant_at ON audit_log (tenant_id, at DESC);
CREATE INDEX idx_audit_at ON audit_log (at DESC);

-- +goose Down
DROP TABLE IF EXISTS audit_log;
