import type { MessageInitShape } from "@bufbuild/protobuf";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { SegmentDefinitionSchema } from "@/gen/cdp/segment/v1/segment_pb";

import { adminClient, analyticsClient, billingClient, campaignClient, channelClient, journeyClient, segmentClient } from "./connect";

export type SegmentDefinitionInit = MessageInitShape<typeof SegmentDefinitionSchema>;

export function useTenants(enabled = true) {
  return useQuery({
    queryKey: ["tenants"],
    queryFn: () => adminClient.listTenants({}),
    // Tenant users cannot list workspaces (operator-only RPC); skip the call.
    enabled,
  });
}

export function useCreateTenant() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { name: string; slug: string }) => adminClient.createTenant(v),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["tenants"] }),
  });
}

export function useSources(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["sources", tenantId],
    queryFn: () => adminClient.listSources({ tenantId: tenantId! }),
    enabled: Boolean(tenantId),
  });
}

export function useCreateSource(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { name: string; kind: string }) =>
      adminClient.createSource({ tenantId, name: v.name, kind: v.kind }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["sources", tenantId] }),
  });
}

export function useCreateApiKey() {
  return useMutation({
    mutationFn: (sourceId: string) => adminClient.createApiKey({ sourceId }),
  });
}

export function useEventSchemas(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["schemas", tenantId],
    queryFn: () => adminClient.listEventSchemas({ tenantId: tenantId! }),
    enabled: Boolean(tenantId),
  });
}

export const PROFILES_PAGE_SIZE = 25;

export function useProfiles(tenantId: string | undefined, offset: number, search = "") {
  return useQuery({
    queryKey: ["profiles", tenantId, offset, search],
    queryFn: () =>
      adminClient.listProfiles({
        tenantId: tenantId!,
        limit: PROFILES_PAGE_SIZE,
        offset,
        search,
      }),
    enabled: Boolean(tenantId),
    placeholderData: (prev) => prev, // keep the previous page while the next loads
  });
}

export function useProfile(tenantId: string | undefined, userId: string | null) {
  return useQuery({
    queryKey: ["profile", tenantId, userId],
    queryFn: () => adminClient.getProfile({ tenantId: tenantId!, userId: userId! }),
    enabled: Boolean(tenantId && userId),
  });
}

export function useComputedTraits(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["computed-traits", tenantId],
    queryFn: () => adminClient.listComputedTraits({ tenantId: tenantId! }),
    enabled: Boolean(tenantId),
  });
}

export function useCreateComputedTrait(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: {
      name: string;
      eventName: string;
      aggregation: number;
      property: string;
      windowDays: number;
    }) => adminClient.createComputedTrait({ tenantId, ...v }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["computed-traits", tenantId] }),
  });
}

export function useDeleteComputedTrait(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (computedTraitId: string) =>
      adminClient.deleteComputedTrait({ tenantId, computedTraitId }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["computed-traits", tenantId] }),
  });
}

export function useSegments(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["segments", tenantId],
    queryFn: () => segmentClient.listSegments({ tenantId: tenantId! }),
    enabled: Boolean(tenantId),
  });
}

export function useCreateSegment(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { name: string; description: string; definition: SegmentDefinitionInit }) =>
      segmentClient.createSegment({ tenantId, ...v }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["segments", tenantId] }),
  });
}

export function useDeleteSegment(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (segmentId: string) => segmentClient.deleteSegment({ tenantId, segmentId }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["segments", tenantId] }),
  });
}

export function useEvaluateSegment(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (segmentId: string) => segmentClient.evaluateSegment({ tenantId, segmentId }),
    onSuccess: (_r, segmentId) => {
      void qc.invalidateQueries({ queryKey: ["segments", tenantId] });
      void qc.invalidateQueries({ queryKey: ["segment-members", tenantId, segmentId] });
    },
  });
}

/**
 * Live audience estimate for an unsaved rule set. Debounced by the caller and
 * keyed on the definition, so TanStack Query dedupes identical drafts and the
 * result is cached while the user edits something unrelated.
 */
export function useSegmentPreview(
  tenantId: string | undefined,
  definition: SegmentDefinitionInit,
  enabled: boolean,
) {
  return useQuery({
    queryKey: ["segment-preview", tenantId, JSON.stringify(definition)],
    queryFn: () => segmentClient.previewSegment({ tenantId: tenantId!, definition }),
    enabled: Boolean(tenantId) && enabled,
    staleTime: 30_000,
    placeholderData: (prev) => prev, // keep the last count visible while refetching
  });
}

export function useCampaigns(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["campaigns", tenantId],
    queryFn: () => campaignClient.listCampaigns({ tenantId: tenantId! }),
    enabled: Boolean(tenantId),
  });
}

export function useCreateCampaign(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: {
      name: string;
      segmentId: string;
      trigger: number;
      channel: number;
      configJson: string;
      subject: string;
      body: string;
      cooldownHours: number;
      variants?: { name: string; subject: string; body: string; weight: number }[];
      goalEvent?: string;
    }) => campaignClient.createCampaign({ tenantId, ...v }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["campaigns", tenantId] }),
  });
}

export function useCampaignStats(tenantId: string | undefined, campaignId: string | null) {
  return useQuery({
    queryKey: ["campaign-stats", tenantId, campaignId],
    queryFn: () =>
      campaignClient.getCampaignStats({ tenantId: tenantId!, campaignId: campaignId! }),
    enabled: Boolean(tenantId && campaignId),
    refetchInterval: 10000, // deliveries and conversions accrue asynchronously
  });
}

export function useSetCampaignStatus(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { campaignId: string; status: number }) =>
      campaignClient.setCampaignStatus({ tenantId, ...v }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["campaigns", tenantId] }),
  });
}

export function useDeleteCampaign(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (campaignId: string) => campaignClient.deleteCampaign({ tenantId, campaignId }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["campaigns", tenantId] }),
  });
}

export function useDeliveries(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["deliveries", tenantId],
    queryFn: () => campaignClient.listDeliveries({ tenantId: tenantId!, limit: 50 }),
    enabled: Boolean(tenantId),
    refetchInterval: 5000, // the worker writes these asynchronously
  });
}

export function useJourneys(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["journeys", tenantId],
    queryFn: () => journeyClient.listJourneys({ tenantId: tenantId! }),
    enabled: Boolean(tenantId),
    refetchInterval: 10000, // run counts move as the worker advances runs
  });
}

export function useCreateJourney(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: {
      name: string;
      segmentId: string;
      trigger: number;
      exitOnSegmentExit: boolean;
      definitionJson: string;
    }) => journeyClient.createJourney({ tenantId, ...v }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["journeys", tenantId] }),
  });
}

export function useSetJourneyStatus(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { journeyId: string; status: number }) =>
      journeyClient.setJourneyStatus({ tenantId, ...v }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["journeys", tenantId] }),
  });
}

export function useDeleteJourney(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (journeyId: string) => journeyClient.deleteJourney({ tenantId, journeyId }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["journeys", tenantId] }),
  });
}

export function useJourneyRuns(tenantId: string | undefined, journeyId: string | null) {
  return useQuery({
    queryKey: ["journey-runs", tenantId, journeyId],
    queryFn: () => journeyClient.listJourneyRuns({ tenantId: tenantId!, journeyId: journeyId! }),
    enabled: Boolean(tenantId && journeyId),
    refetchInterval: 5000, // the worker advances runs asynchronously
  });
}

export function useFunnel(tenantId: string | undefined, steps: string[], enabled: boolean) {
  return useQuery({
    queryKey: ["funnel", tenantId, steps],
    queryFn: () => analyticsClient.funnel({ tenantId: tenantId!, steps }),
    enabled: Boolean(tenantId) && enabled,
  });
}

/** One user's raw event timeline (ClickHouse), newest first. */
export function useUserEvents(tenantId: string | undefined, userId: string | undefined) {
  return useQuery({
    queryKey: ["user-events", tenantId, userId],
    queryFn: () => analyticsClient.userEvents({ tenantId: tenantId!, userId: userId!, limit: 100 }),
    enabled: Boolean(tenantId && userId),
  });
}

/** Every message (email/sms/push/webhook) sent to one user. */
export function useUserDeliveries(tenantId: string | undefined, userId: string | undefined) {
  return useQuery({
    queryKey: ["user-deliveries", tenantId, userId],
    queryFn: () =>
      campaignClient.listDeliveries({ tenantId: tenantId!, userId: userId!, limit: 100 }),
    enabled: Boolean(tenantId && userId),
  });
}

export function useRetention(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["retention", tenantId],
    queryFn: () => analyticsClient.retention({ tenantId: tenantId! }),
    enabled: Boolean(tenantId),
  });
}

export function useProviders(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["providers", tenantId],
    queryFn: () => channelClient.listProviders({ tenantId: tenantId! }),
    enabled: Boolean(tenantId),
  });
}

export function useCreateProvider(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: {
      channel: string;
      kind: string;
      name: string;
      configJson: string;
      isDefault: boolean;
    }) => channelClient.createProvider({ tenantId, ...v }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["providers", tenantId] }),
  });
}

export function useDeleteProvider(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (providerId: string) => channelClient.deleteProvider({ tenantId, providerId }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["providers", tenantId] }),
  });
}

export function useTestProvider(tenantId: string) {
  return useMutation({
    mutationFn: (v: { providerId: string; to: string }) =>
      channelClient.testProvider({ tenantId, ...v }),
  });
}

export function useSegmentMembers(tenantId: string | undefined, segmentId: string | null) {
  return useQuery({
    queryKey: ["segment-members", tenantId, segmentId],
    queryFn: () =>
      segmentClient.listSegmentMembers({ tenantId: tenantId!, segmentId: segmentId!, limit: 100 }),
    enabled: Boolean(tenantId && segmentId),
  });
}

export function useMcpTokens(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["mcp-tokens", tenantId],
    queryFn: () => adminClient.listMcpTokens({ tenantId: tenantId! }),
    enabled: Boolean(tenantId),
  });
}

export function useCreateMcpToken(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) => adminClient.createMcpToken({ tenantId, name }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["mcp-tokens", tenantId] }),
  });
}

export function useDeleteMcpToken(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (tokenId: string) => adminClient.deleteMcpToken({ tenantId, tokenId }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["mcp-tokens", tenantId] }),
  });
}

export function useUsage(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["usage", tenantId],
    queryFn: () => billingClient.getUsage({ tenantId: tenantId! }),
    enabled: Boolean(tenantId),
  });
}

export function usePlans(enabled: boolean) {
  return useQuery({
    queryKey: ["plans"],
    queryFn: () => billingClient.listPlans({}),
    enabled, // operator-only RPC
  });
}

export function useSetTenantPlan(tenantId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (planId: string) => billingClient.setTenantPlan({ tenantId, planId }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["usage", tenantId] }),
  });
}

// useCreateCheckout starts a payment; resolve with the gateway redirect URL to
// send the browser to. The plan is activated only when the gateway calls back.
export function useCreateCheckout(tenantId: string) {
  return useMutation({
    mutationFn: (vars: { planId: string; periodMonths?: number }) =>
      billingClient.createCheckout({ tenantId, planId: vars.planId, periodMonths: vars.periodMonths ?? 1 }),
  });
}

export function usePayments(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["payments", tenantId],
    queryFn: () => billingClient.listPayments({ tenantId: tenantId! }),
    enabled: Boolean(tenantId),
  });
}

export function useAuditLog(tenantId: string | undefined) {
  return useQuery({
    queryKey: ["audit", tenantId],
    // A tenant user must scope to its own tenant; operators pass "" for all.
    queryFn: () => adminClient.listAuditLog({ tenantId: tenantId ?? "", limit: 100 }),
    refetchInterval: 10000,
  });
}
