package worker

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
)

func TestPickVariantDeterministic(t *testing.T) {
	variants := []variantDef{{Name: "A", Weight: 50}, {Name: "B", Weight: 50}}
	campaignID := uuid.New()
	for i := range 100 {
		user := fmt.Sprintf("user-%d", i)
		first := pickVariant(campaignID, user, variants)
		for range 5 {
			if got := pickVariant(campaignID, user, variants); got.Name != first.Name {
				t.Fatalf("assignment for %s flapped: %s vs %s", user, first.Name, got.Name)
			}
		}
	}
}

func TestPickVariantSplit(t *testing.T) {
	cases := map[string]struct {
		variants []variantDef
		wantA    float64 // expected share of variant A
	}{
		"50/50":        {[]variantDef{{Name: "A", Weight: 50}, {Name: "B", Weight: 50}}, 0.50},
		"90/10":        {[]variantDef{{Name: "A", Weight: 90}, {Name: "B", Weight: 10}}, 0.90},
		"zero weights": {[]variantDef{{Name: "A"}, {Name: "B"}}, 0.50}, // falls back to equal
	}
	campaignID := uuid.New()
	const n = 20000
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			hits := 0
			for i := range n {
				if pickVariant(campaignID, fmt.Sprintf("user-%d", i), tc.variants).Name == "A" {
					hits++
				}
			}
			got := float64(hits) / n
			if got < tc.wantA-0.02 || got > tc.wantA+0.02 {
				t.Errorf("variant A share = %.3f, want %.2f ± 0.02", got, tc.wantA)
			}
		})
	}
}
