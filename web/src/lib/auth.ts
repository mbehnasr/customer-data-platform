import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

export type Me = { email: string; role: string };

async function fetchJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init);
  const body = (await res.json().catch(() => ({}))) as T & { error?: string };
  if (!res.ok) throw new Error(body.error ?? `${res.status}`);
  return body;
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

export function useLogin() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { email: string; password: string }) =>
      fetchJSON<Me>("/auth/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(v),
      }),
    onSuccess: () => qc.invalidateQueries(), // refetch everything with the session
  });
}

export function useLogout() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => fetchJSON<{ status: string }>("/auth/logout", { method: "POST" }),
    onSuccess: () => qc.invalidateQueries(),
  });
}
