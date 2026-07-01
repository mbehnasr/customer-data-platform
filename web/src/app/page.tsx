"use client";

import { useState } from "react";

import { Button, Card, Input } from "@/components/ui";
import type { Source, Tenant } from "@/gen/cdp/admin/v1/admin_pb";
import {
  useCreateApiKey,
  useCreateSource,
  useCreateTenant,
  useEventSchemas,
  useSources,
  useTenants,
} from "@/lib/api";

export default function Home() {
  const tenants = useTenants();
  const [selected, setSelected] = useState<string | null>(null);
  const selectedTenant = tenants.data?.tenants.find((t) => t.id === selected) ?? null;

  return (
    <main className="mx-auto max-w-5xl p-8">
      <header className="mb-6">
        <h1 className="text-2xl font-semibold">CDP Console</h1>
        <p className="text-sm text-neutral-500">Manage workspaces, sources, API keys, and the event catalog.</p>
      </header>

      <div className="grid grid-cols-1 gap-6 md:grid-cols-[280px_1fr]">
        <WorkspaceList
          tenants={tenants.data?.tenants ?? []}
          loading={tenants.isLoading}
          selected={selected}
          onSelect={setSelected}
        />
        <div className="space-y-6">
          {selectedTenant ? (
            <>
              <SourcesPanel tenant={selectedTenant} />
              <SchemasPanel tenantId={selectedTenant.id} />
            </>
          ) : (
            <Card>
              <p className="text-sm text-neutral-500">
                Select or create a workspace to manage its sources, keys, and events.
              </p>
            </Card>
          )}
        </div>
      </div>
    </main>
  );
}

function WorkspaceList({
  tenants,
  loading,
  selected,
  onSelect,
}: {
  tenants: Tenant[];
  loading: boolean;
  selected: string | null;
  onSelect: (id: string) => void;
}) {
  const create = useCreateTenant();
  const [name, setName] = useState("");

  return (
    <Card title="Workspaces">
      {loading && <p className="text-sm text-neutral-500">Loading…</p>}
      <ul className="space-y-1">
        {tenants.map((t) => (
          <li key={t.id}>
            <button
              onClick={() => onSelect(t.id)}
              className={`w-full rounded-md px-3 py-2 text-left text-sm ${
                selected === t.id ? "bg-neutral-900 text-white" : "hover:bg-neutral-100"
              }`}
            >
              <div className="font-medium">{t.name}</div>
              <div className={`text-xs ${selected === t.id ? "text-neutral-300" : "text-neutral-500"}`}>
                {t.slug}
              </div>
            </button>
          </li>
        ))}
      </ul>

      <form
        className="mt-4 space-y-2 border-t pt-4"
        onSubmit={(e) => {
          e.preventDefault();
          const trimmed = name.trim();
          const slug = trimmed.toLowerCase().replace(/\s+/g, "-");
          if (!slug) return;
          create.mutate({ name: trimmed, slug }, { onSuccess: () => setName("") });
        }}
      >
        <Input placeholder="New workspace name" value={name} onChange={(e) => setName(e.target.value)} />
        <Button type="submit" disabled={create.isPending} className="w-full">
          {create.isPending ? "Creating…" : "Create workspace"}
        </Button>
        {create.error && <p className="text-xs text-red-600">{String(create.error)}</p>}
      </form>
    </Card>
  );
}

function SourcesPanel({ tenant }: { tenant: Tenant }) {
  const sources = useSources(tenant.id);
  const createSource = useCreateSource(tenant.id);
  const [name, setName] = useState("");
  const [kind, setKind] = useState("web");

  return (
    <Card title={`Sources — ${tenant.name}`}>
      {sources.isLoading && <p className="text-sm text-neutral-500">Loading…</p>}
      <ul className="space-y-3">
        {sources.data?.sources.length === 0 && <li className="text-sm text-neutral-500">No sources yet.</li>}
        {sources.data?.sources.map((s) => <SourceRow key={s.id} source={s} />)}
      </ul>

      <form
        className="mt-4 flex flex-wrap gap-2 border-t pt-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (!name.trim()) return;
          createSource.mutate({ name: name.trim(), kind }, { onSuccess: () => setName("") });
        }}
      >
        <Input
          className="flex-1"
          placeholder="Source name"
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <select
          value={kind}
          onChange={(e) => setKind(e.target.value)}
          className="rounded-md border border-neutral-300 bg-white px-3 py-1.5 text-sm"
        >
          <option value="web">web</option>
          <option value="ios">ios</option>
          <option value="android">android</option>
          <option value="server">server</option>
        </select>
        <Button type="submit" disabled={createSource.isPending}>
          Add source
        </Button>
      </form>
    </Card>
  );
}

function SourceRow({ source }: { source: Source }) {
  const createKey = useCreateApiKey();
  const [secret, setSecret] = useState<string | null>(null);

  return (
    <li className="rounded-md border p-3">
      <div className="flex items-center justify-between">
        <div>
          <div className="font-medium">{source.name}</div>
          <div className="text-xs text-neutral-500">{source.kind}</div>
        </div>
        <Button
          onClick={() =>
            createKey.mutate(source.id, { onSuccess: (r) => setSecret(r.apiKey?.secret ?? "") })
          }
          disabled={createKey.isPending}
        >
          {createKey.isPending ? "Minting…" : "New API key"}
        </Button>
      </div>
      {secret && (
        <div className="mt-3 rounded-md border border-amber-300 bg-amber-50 p-3">
          <p className="text-xs font-medium text-amber-800">Copy this key now — it is shown only once.</p>
          <code className="mt-1 block break-all rounded bg-white px-2 py-1 text-xs">{secret}</code>
        </div>
      )}
    </li>
  );
}

function SchemasPanel({ tenantId }: { tenantId: string }) {
  const schemas = useEventSchemas(tenantId);

  return (
    <Card title="Event schema catalog">
      {schemas.isLoading && <p className="text-sm text-neutral-500">Loading…</p>}
      {schemas.data?.schemas.length === 0 && (
        <p className="text-sm text-neutral-500">No events seen yet — send one through the gateway.</p>
      )}
      <ul className="space-y-2">
        {schemas.data?.schemas.map((s) => (
          <li key={s.eventName} className="rounded-md border p-3">
            <div className="flex items-center justify-between">
              <span className="font-medium">{s.eventName}</span>
              <span className="text-xs text-neutral-500">{s.seenCount.toString()} seen</span>
            </div>
            {s.properties.length > 0 && (
              <div className="mt-2 flex flex-wrap gap-1">
                {s.properties.map((p) => (
                  <span
                    key={p.name}
                    className="rounded bg-neutral-100 px-2 py-0.5 text-xs text-neutral-600"
                  >
                    {p.name}: {p.type}
                  </span>
                ))}
              </div>
            )}
          </li>
        ))}
      </ul>
    </Card>
  );
}
