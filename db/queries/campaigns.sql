-- name: CreateCampaign :one
INSERT INTO campaigns (tenant_id, name, segment_id, trigger, channel, config, subject, body, cooldown_hours, variants, goal_event)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: ListCampaigns :many
SELECT * FROM campaigns WHERE tenant_id = $1 ORDER BY created_at DESC;

-- name: GetCampaign :one
SELECT * FROM campaigns WHERE tenant_id = $1 AND id = $2;

-- name: ListActiveCampaignsBySegment :many
SELECT * FROM campaigns WHERE segment_id = $1 AND status = 'active';

-- name: SetCampaignStatus :execrows
UPDATE campaigns SET status = $3, updated_at = now()
WHERE tenant_id = $1 AND id = $2;

-- name: DeleteCampaign :execrows
DELETE FROM campaigns WHERE tenant_id = $1 AND id = $2;

-- name: CreateDelivery :one
INSERT INTO deliveries (tenant_id, campaign_id, journey_id, user_id, channel, status, detail, variant)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: LastSentDelivery :one
SELECT created_at FROM deliveries
WHERE campaign_id = $1 AND user_id = $2 AND status = 'sent'
ORDER BY created_at DESC
LIMIT 1;

-- name: CampaignVariantOutcomes :many
SELECT variant, status, count(*) AS n
FROM deliveries
WHERE campaign_id = $1
GROUP BY variant, status;

-- name: CampaignVariantRecipients :many
SELECT variant, user_id, min(created_at)::timestamptz AS first_sent
FROM deliveries
WHERE campaign_id = $1 AND status = 'sent'
GROUP BY variant, user_id
LIMIT 20000;

-- name: ListDeliveriesByTenant :many
SELECT d.*, coalesce(c.name, j.name, '')::text AS campaign_name
FROM deliveries d
LEFT JOIN campaigns c ON c.id = d.campaign_id
LEFT JOIN journeys j ON j.id = d.journey_id
WHERE d.tenant_id = $1
ORDER BY d.created_at DESC
LIMIT $2 OFFSET $3;

-- name: ListDeliveriesByUser :many
-- Every message sent to one person, across campaigns and journeys.
SELECT d.*, coalesce(c.name, j.name, '')::text AS campaign_name
FROM deliveries d
LEFT JOIN campaigns c ON c.id = d.campaign_id
LEFT JOIN journeys j ON j.id = d.journey_id
WHERE d.tenant_id = $1 AND d.user_id = $2
ORDER BY d.created_at DESC
LIMIT $3;
