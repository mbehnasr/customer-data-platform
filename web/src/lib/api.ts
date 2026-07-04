import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { adminClient } from "./connect";

export function useTenants() {
  return useQuery({
    queryKey: ["tenants"],
    queryFn: () => adminClient.listTenants({}),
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

export function useProfiles(tenantId: string | undefined, offset: number) {
  return useQuery({
    queryKey: ["profiles", tenantId, offset],
    queryFn: () =>
      adminClient.listProfiles({ tenantId: tenantId!, limit: PROFILES_PAGE_SIZE, offset }),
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
