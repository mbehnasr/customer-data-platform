import { createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";

import { AdminService } from "@/gen/cdp/admin/v1/admin_pb";
import { AnalyticsService } from "@/gen/cdp/analytics/v1/analytics_pb";
import { BillingService } from "@/gen/cdp/billing/v1/billing_pb";
import { CampaignService } from "@/gen/cdp/campaign/v1/campaign_pb";
import { ChannelService } from "@/gen/cdp/channel/v1/channel_pb";
import { JourneyService } from "@/gen/cdp/journey/v1/journey_pb";
import { SegmentService } from "@/gen/cdp/segment/v1/segment_pb";

// Same-origin base URL; Next.js rewrites proxy the RPC paths to the control-plane.
const transport = createConnectTransport({ baseUrl: "/" });

export const adminClient = createClient(AdminService, transport);
export const segmentClient = createClient(SegmentService, transport);
export const campaignClient = createClient(CampaignService, transport);
export const analyticsClient = createClient(AnalyticsService, transport);
export const channelClient = createClient(ChannelService, transport);
export const journeyClient = createClient(JourneyService, transport);
export const billingClient = createClient(BillingService, transport);
