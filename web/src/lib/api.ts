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
