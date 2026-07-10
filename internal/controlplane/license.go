package controlplane

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"

	"github.com/mbehnasr/customer-data-platform/internal/license"
)

// serviceFeature maps a gated Connect service to the license feature it needs.
// Services not listed here (Admin, Segment) are OSS-core and always available.
var serviceFeature = map[string]string{
	"cdp.campaign.v1.CampaignService":   license.FeatureCampaigns,
	"cdp.journey.v1.JourneyService":     license.FeatureCampaigns, // journeys are campaign orchestration
	"cdp.analytics.v1.AnalyticsService": license.FeatureAnalytics,
}

// LicenseInterceptor rejects calls to licensed services when the feature is not
// enabled, returning Unimplemented with a clear message. It runs after auth so
// unauthenticated callers still get 401 first.
func LicenseInterceptor(lic *license.License) connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			service := serviceName(req.Spec().Procedure)
			if feature, gated := serviceFeature[service]; gated && !lic.Enabled(feature) {
				return nil, connect.NewError(connect.CodeUnimplemented,
					fmt.Errorf("the %q feature is not licensed for this deployment", feature))
			}
			return next(ctx, req)
		}
	}
}

// serviceName extracts "cdp.campaign.v1.CampaignService" from a procedure path.
func serviceName(procedure string) string {
	trimmed := strings.TrimPrefix(procedure, "/")
	if i := strings.LastIndex(trimmed, "/"); i >= 0 {
		return trimmed[:i]
	}
	return trimmed
}
