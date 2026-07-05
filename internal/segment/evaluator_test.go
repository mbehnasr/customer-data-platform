package segment_test

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"

	segmentv1 "github.com/mbehnasr/customer-data-platform/gen/cdp/segment/v1"
	"github.com/mbehnasr/customer-data-platform/internal/segment"
	"github.com/mbehnasr/customer-data-platform/internal/storage"
	"github.com/mbehnasr/customer-data-platform/internal/storage/dbgen"
)

// Exercises trait-condition evaluation against Postgres (no event conditions, so
// ClickHouse is not touched). Skipped unless DATABASE_URL is set.
func TestEvaluateTraitConditions(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping evaluator integration test")
	}
	ctx := context.Background()
	pool, err := storage.NewPool(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close) // after row cleanups (LIFO), unlike a defer
	q := dbgen.New(pool)

	tenant, err := q.CreateTenant(ctx, dbgen.CreateTenantParams{
		Name: "Segments",
		Slug: "seg-" + uuid.NewString()[:8],
		Plan: "free",
	})
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id = $1", tenant.ID) })

	seed := map[string]string{
		"user-pro":  `{"plan": "pro", "ltv": 120}`,
		"user-free": `{"plan": "free", "ltv": 10}`,
		"user-bare": `{}`,
	}
	for userID, traits := range seed {
		if _, err := q.UpsertProfileTraits(ctx, dbgen.UpsertProfileTraitsParams{
			TenantID: tenant.ID,
			UserID:   userID,
			Traits:   []byte(traits),
		}); err != nil {
			t.Fatalf("seed profile %s: %v", userID, err)
		}
	}

	eval := segment.New(pool, nil)
	cases := []struct {
		name string
		def  *segmentv1.SegmentDefinition
		want []string
	}{
		{
			name: "eq",
			def: &segmentv1.SegmentDefinition{TraitConditions: []*segmentv1.TraitCondition{
				{Trait: "plan", Op: segmentv1.TraitOp_TRAIT_OP_EQ, Value: "pro"},
			}},
			want: []string{"user-pro"},
		},
		{
			name: "numeric gt",
			def: &segmentv1.SegmentDefinition{TraitConditions: []*segmentv1.TraitCondition{
				{Trait: "ltv", Op: segmentv1.TraitOp_TRAIT_OP_GT, Value: "100"},
			}},
			want: []string{"user-pro"},
		},
		{
			name: "neq includes missing trait",
			def: &segmentv1.SegmentDefinition{TraitConditions: []*segmentv1.TraitCondition{
				{Trait: "plan", Op: segmentv1.TraitOp_TRAIT_OP_NEQ, Value: "pro"},
			}},
			want: []string{"user-bare", "user-free"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defJSON, err := protojson.Marshal(tc.def)
			if err != nil {
				t.Fatalf("marshal def: %v", err)
			}
			seg, err := q.CreateSegment(ctx, dbgen.CreateSegmentParams{
				TenantID:   tenant.ID,
				Name:       "seg-" + tc.name,
				Definition: defJSON,
			})
			if err != nil {
				t.Fatalf("create segment: %v", err)
			}
			count, err := eval.Evaluate(ctx, seg)
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if int(count) != len(tc.want) {
				t.Fatalf("member count = %d, want %d", count, len(tc.want))
			}
			members, err := q.ListSegmentMembers(ctx, dbgen.ListSegmentMembersParams{
				SegmentID: seg.ID, Limit: 10,
			})
			if err != nil {
				t.Fatalf("list members: %v", err)
			}
			got := make([]string, len(members))
			for i, m := range members {
				got[i] = m.UserID
			}
			for i, w := range tc.want {
				if i >= len(got) || got[i] != w {
					t.Fatalf("members = %v, want %v", got, tc.want)
				}
			}
		})
	}
}
