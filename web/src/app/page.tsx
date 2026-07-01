"use client";

import { useQuery } from "@tanstack/react-query";

import { adminClient } from "@/lib/connect";

export default function Home() {
  const { data, isLoading, error } = useQuery({
    queryKey: ["tenants"],
    queryFn: () => adminClient.listTenants({}),
  });

  return (
    <main className="mx-auto max-w-4xl p-8">
      <h1 className="text-2xl font-semibold">CDP Console</h1>
      <p className="mt-1 text-sm text-neutral-500">Workspaces</p>

      {isLoading && <p className="mt-6 text-neutral-500">Loading…</p>}
      {error && <p className="mt-6 text-red-600">Failed to load: {String(error)}</p>}

      {data && (
        <ul className="mt-6 divide-y rounded-lg border bg-white">
          {data.tenants.length === 0 && (
            <li className="p-4 text-neutral-500">No workspaces yet.</li>
          )}
          {data.tenants.map((t) => (
            <li key={t.id} className="flex items-center justify-between p-4">
              <div>
                <div className="font-medium">{t.name}</div>
                <div className="text-sm text-neutral-500">{t.slug}</div>
              </div>
              <span className="rounded bg-neutral-100 px-2 py-1 text-xs font-medium uppercase text-neutral-600">
                {t.plan}
              </span>
            </li>
          ))}
        </ul>
      )}
    </main>
  );
}
