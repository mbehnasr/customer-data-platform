import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

export type Me = {
  kind: "operator" | "tenant_user";
  email: string;
  role: string;
  tenantId?: string;
  tenantName?: string;
  tenantSlug?: string;
};

export type SignupResult = {
  tenantId: string;
  tenantName: string;
  tenantSlug: string;
  email: string;
  sourceId: string;
  apiKey: string; // shown exactly once
};

async function fetchJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init);
  const body = (await res.json().catch(() => ({}))) as T & { error?: string };
  if (!res.ok) throw new Error(body.error ?? `${res.status}`);
  return body;
}

const postJSON = <T,>(url: string, v: unknown) =>
  fetchJSON<T>(url, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(v),
  });

// Public auth config (does the deployment offer SSO?). Cached; never fails hard.
export function useAuthConfig() {
  return useQuery<{ oidc: boolean; idps?: string[] }>({
    queryKey: ["auth-config"],
    queryFn: async () => {
      const res = await fetch("/auth/config");
      if (!res.ok) return { oidc: false, idps: [] };
      return (await res.json()) as { oidc: boolean; idps?: string[] };
    },
    staleTime: 5 * 60_000,
  });
}

// null = not logged in (the query succeeds so it doesn't retry-loop on 401).
export function useMe() {
  return useQuery<Me | null>({
    queryKey: ["me"],
    queryFn: async () => {
      const res = await fetch("/auth/me");
      if (res.status === 401) return null;
      if (!res.ok) throw new Error(`${res.status}`);
      return (await res.json()) as Me;
    },
    staleTime: 60_000,
  });
}

export function useLogin(kind: "operator" | "tenant_user") {
  const qc = useQueryClient();
  const url = kind === "operator" ? "/auth/login" : "/auth/tenant/login";
  return useMutation({
    mutationFn: (v: { email: string; password: string }) => postJSON<Me>(url, v),
    onSuccess: () => qc.invalidateQueries(), // refetch everything with the session
  });
}

export function useSignup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { company: string; email: string; password: string }) =>
      postJSON<SignupResult>("/auth/signup", v),
    onSuccess: () => qc.invalidateQueries(),
  });
}

export function useLogout(kind: "operator" | "tenant_user") {
  const qc = useQueryClient();
  const url = kind === "operator" ? "/auth/logout" : "/auth/tenant/logout";
  return useMutation({
    mutationFn: () => fetchJSON<{ status: string }>(url, { method: "POST" }),
    onSuccess: () => qc.invalidateQueries(),
  });
}
