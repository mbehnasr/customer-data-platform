/** @type {import('next').NextConfig} */
const nextConfig = {
  // Proxy Connect-RPC calls to the control-plane, avoiding CORS in development.
  async rewrites() {
    const controlplane = process.env.CONTROLPLANE_URL || "http://localhost:8090";
    return [
      {
        source: "/cdp.admin.v1.AdminService/:method",
        destination: `${controlplane}/cdp.admin.v1.AdminService/:method`,
      },
      {
        source: "/cdp.segment.v1.SegmentService/:method",
        destination: `${controlplane}/cdp.segment.v1.SegmentService/:method`,
      },
      {
        source: "/cdp.campaign.v1.CampaignService/:method",
        destination: `${controlplane}/cdp.campaign.v1.CampaignService/:method`,
      },
      {
        source: "/cdp.analytics.v1.AnalyticsService/:method",
        destination: `${controlplane}/cdp.analytics.v1.AnalyticsService/:method`,
      },
      {
        source: "/cdp.journey.v1.JourneyService/:method",
        destination: `${controlplane}/cdp.journey.v1.JourneyService/:method`,
      },
      {
        source: "/cdp.billing.v1.BillingService/:method",
        destination: `${controlplane}/cdp.billing.v1.BillingService/:method`,
      },
      {
        source: "/live/events",
        destination: `${controlplane}/live/events`,
      },
      {
        source: "/cdp.channel.v1.ChannelService/:method",
        destination: `${controlplane}/cdp.channel.v1.ChannelService/:method`,
      },
      {
        source: "/auth/:path*",
        destination: `${controlplane}/auth/:path*`,
      },
    ];
  },
};

export default nextConfig;
