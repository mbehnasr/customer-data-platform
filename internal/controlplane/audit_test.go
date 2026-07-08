package controlplane

import "testing"

func TestIsMutation(t *testing.T) {
	cases := map[string]bool{
		"/cdp.campaign.v1.CampaignService/CreateCampaign":    true,
		"/cdp.campaign.v1.CampaignService/DeleteCampaign":    true,
		"/cdp.campaign.v1.CampaignService/SetCampaignStatus": true,
		"/cdp.segment.v1.SegmentService/EvaluateSegment":     true,
		"/cdp.channel.v1.ChannelService/TestProvider":        true,
		"/cdp.admin.v1.AdminService/ListTenants":             false,
		"/cdp.admin.v1.AdminService/GetProfile":              false,
		"/cdp.analytics.v1.AnalyticsService/Funnel":          false,
		"/cdp.admin.v1.AdminService/ListAuditLog":            false,
	}
	for procedure, want := range cases {
		if got := isMutation(procedure); got != want {
			t.Errorf("isMutation(%q) = %v, want %v", procedure, got, want)
		}
	}
}

func TestAuditAction(t *testing.T) {
	cases := map[string]string{
		"/cdp.campaign.v1.CampaignService/CreateCampaign":    "campaign.create",
		"/cdp.segment.v1.SegmentService/DeleteSegment":       "segment.delete",
		"/cdp.segment.v1.SegmentService/EvaluateSegment":     "segment.evaluate",
		"/cdp.channel.v1.ChannelService/TestProvider":        "provider.test",
		"/cdp.campaign.v1.CampaignService/SetCampaignStatus": "campaignstatus.set",
	}
	for procedure, want := range cases {
		if got := auditAction(procedure); got != want {
			t.Errorf("auditAction(%q) = %q, want %q", procedure, got, want)
		}
	}
}
