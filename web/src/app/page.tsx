"use client";

import { useState } from "react";

import { timestampDate } from "@bufbuild/protobuf/wkt";

import { Badge, Button, Card, Input } from "@/components/ui";
import type { Profile, Source, Tenant } from "@/gen/cdp/admin/v1/admin_pb";
import {
  PROFILES_PAGE_SIZE,
  useCreateApiKey,
  useCreateSource,
  useCreateTenant,
  useEventSchemas,
  useProfile,
  useProfiles,
  useSources,
  useTenants,
} from "@/lib/api";

const TABS = ["Sources & keys", "Event catalog", "Profiles"] as const;
type Tab = (typeof TABS)[number];

export default function Home() {
  const tenants = useTenants();
  const [selected, setSelected] = useState<string | null>(null);
  const [tab, setTab] = useState<Tab>("Sources & keys");
  const selectedTenant = tenants.data?.tenants.find((t) => t.id === selected) ?? null;

  return (
    <>
      <header className="sticky top-0 z-10 border-b border-stone-200 bg-[#faf9f5]/80 backdrop-blur">
        <div className="mx-auto flex max-w-6xl items-center justify-between px-6 py-3.5">
          <div className="flex items-center gap-2.5">
            <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-[#c96442] text-sm font-bold text-white">
              C
            </span>
            <span className="font-semibold tracking-tight">CDP Console</span>
          </div>
          <span className="text-xs text-stone-500">Customer Data Platform</span>
        </div>
      </header>

      <main className="mx-auto grid max-w-6xl grid-cols-1 gap-6 px-6 py-8 md:grid-cols-[260px_1fr]">
        <WorkspaceSidebar
          tenants={tenants.data?.tenants ?? []}
          loading={tenants.isLoading}
          selected={selected}
          onSelect={setSelected}
        />
        <div className="space-y-6">
          {selectedTenant ? (
            <>
              <div className="flex gap-1 rounded-xl border border-stone-200 bg-white p-1 shadow-sm">
                {TABS.map((t) => (
                  <button
                    key={t}
                    onClick={() => setTab(t)}
                    className={`flex-1 rounded-lg px-3 py-1.5 text-sm font-medium transition ${
                      tab === t
                        ? "bg-[#f3e6df] text-[#b5563a]"
                        : "text-stone-600 hover:bg-stone-50"
                    }`}
                  >
                    {t}
                  </button>
                ))}
              </div>
              {tab === "Sources & keys" && <SourcesPanel tenant={selectedTenant} />}
              {tab === "Event catalog" && <SchemasPanel tenantId={selectedTenant.id} />}
              {tab === "Profiles" && <ProfilesPanel tenantId={selectedTenant.id} />}
            </>
          ) : (
            <Card>
              <div className="flex flex-col items-center justify-center gap-1 py-10 text-center">
                <p className="text-sm font-medium text-stone-700">No workspace selected</p>
                <p className="text-sm text-stone-500">
                  Pick a workspace on the left, or create one to manage its sources and keys.
                </p>
              </div>
            </Card>
          )}
        </div>
      </main>
    </>
  );
}

function WorkspaceSidebar({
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
    <aside className="space-y-3">
      <h2 className="px-1 text-xs font-semibold uppercase tracking-wider text-stone-500">
        Workspaces
      </h2>
      <nav className="space-y-1">
        {loading && <p className="px-1 text-sm text-stone-400">Loading…</p>}
        {tenants.map((t) => {
          const active = selected === t.id;
          return (
            <button
              key={t.id}
              onClick={() => onSelect(t.id)}
              className={`w-full rounded-lg px-3 py-2 text-left outline-none transition ${
                active
                  ? "bg-[#f3e6df] ring-1 ring-[#c96442]/40"
                  : "hover:bg-stone-100"
              }`}
            >
              <div className="text-sm font-medium text-stone-800">{t.name}</div>
              <div className="text-xs text-stone-500">{t.slug}</div>
            </button>
          );
        })}
      </nav>

      <form
        className="space-y-2 border-t border-stone-200 pt-3"
        onSubmit={(e) => {
          e.preventDefault();
          const trimmed = name.trim();
          const slug = trimmed.toLowerCase().replace(/\s+/g, "-");
          if (!slug) return;
          create.mutate({ name: trimmed, slug }, { onSuccess: () => setName("") });
        }}
      >
        <Input placeholder="New workspace" value={name} onChange={(e) => setName(e.target.value)} />
        <Button type="submit" disabled={create.isPending} className="w-full">
          {create.isPending ? "Creating…" : "Create workspace"}
        </Button>
        {create.error && <p className="text-xs text-red-600">{String(create.error)}</p>}
      </form>
    </aside>
  );
}

function SourcesPanel({ tenant }: { tenant: Tenant }) {
  const sources = useSources(tenant.id);
  const createSource = useCreateSource(tenant.id);
  const [name, setName] = useState("");
  const [kind, setKind] = useState("web");

  return (
    <Card title={`Sources · ${tenant.name}`}>
      {sources.isLoading && <p className="text-sm text-stone-400">Loading…</p>}
      <ul className="space-y-2.5">
        {sources.data?.sources.length === 0 && (
          <li className="rounded-lg border border-dashed border-stone-200 p-4 text-center text-sm text-stone-500">
            No sources yet — add one below to start ingesting.
          </li>
        )}
        {sources.data?.sources.map((s) => <SourceRow key={s.id} source={s} />)}
      </ul>

      <form
        className="mt-4 flex flex-wrap gap-2 border-t border-stone-100 pt-4"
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
          className="rounded-lg border border-stone-300 bg-white px-3 py-2 text-sm outline-none focus:border-[#c96442] focus:ring-2 focus:ring-[#c96442]/20"
        >
          <option value="web">web</option>
          <option value="ios">ios</option>
          <option value="android">android</option>
          <option value="server">server</option>
        </select>
        <Button type="submit" variant="secondary" disabled={createSource.isPending}>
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
    <li className="rounded-lg border border-stone-200 p-3.5">
      <div className="flex items-center justify-between gap-3">
        <div className="flex items-center gap-2.5">
          <span className="font-medium text-stone-800">{source.name}</span>
          <Badge className="bg-stone-100 text-stone-600">{source.kind}</Badge>
        </div>
        <Button
          variant="secondary"
          onClick={() =>
            createKey.mutate(source.id, { onSuccess: (r) => setSecret(r.apiKey?.secret ?? "") })
          }
          disabled={createKey.isPending}
        >
          {createKey.isPending ? "Minting…" : "New API key"}
        </Button>
      </div>
      {secret && (
        <div className="mt-3 rounded-lg border border-amber-300 bg-amber-50 p-3">
          <p className="text-xs font-medium text-amber-800">
            Copy this key now — it is shown only once.
          </p>
          <code className="mt-1.5 block break-all rounded bg-white px-2 py-1.5 text-xs text-stone-800">
            {secret}
          </code>
        </div>
      )}
    </li>
  );
}

function ProfilesPanel({ tenantId }: { tenantId: string }) {
  const [offset, setOffset] = useState(0);
  const [openUserId, setOpenUserId] = useState<string | null>(null);
  const profiles = useProfiles(tenantId, offset);
  const total = Number(profiles.data?.total ?? 0n);

  return (
    <Card
      title="Profiles"
      actions={
        total > 0 ? (
          <span className="text-xs text-stone-500">
            {offset + 1}–{Math.min(offset + PROFILES_PAGE_SIZE, total)} of {total}
          </span>
        ) : undefined
      }
    >
      {profiles.isLoading && <p className="text-sm text-stone-400">Loading…</p>}
      {profiles.data?.profiles.length === 0 && (
        <p className="rounded-lg border border-dashed border-stone-200 p-4 text-center text-sm text-stone-500">
          No profiles yet — they appear when events carry a user id (identify or track).
        </p>
      )}
      <ul className="space-y-2.5">
        {profiles.data?.profiles.map((p) => (
          <ProfileRow
            key={p.id}
            profile={p}
            tenantId={tenantId}
            open={openUserId === p.userId}
            onToggle={() => setOpenUserId(openUserId === p.userId ? null : p.userId)}
          />
        ))}
      </ul>
      {total > PROFILES_PAGE_SIZE && (
        <div className="mt-4 flex items-center justify-end gap-2 border-t border-stone-100 pt-4">
          <Button
            variant="secondary"
            disabled={offset === 0}
            onClick={() => setOffset(Math.max(0, offset - PROFILES_PAGE_SIZE))}
          >
            Previous
          </Button>
          <Button
            variant="secondary"
            disabled={offset + PROFILES_PAGE_SIZE >= total}
            onClick={() => setOffset(offset + PROFILES_PAGE_SIZE)}
          >
            Next
          </Button>
        </div>
      )}
    </Card>
  );
}

function ProfileRow({
  profile,
  tenantId,
  open,
  onToggle,
}: {
  profile: Profile;
  tenantId: string;
  open: boolean;
  onToggle: () => void;
}) {
  const detail = useProfile(tenantId, open ? profile.userId : null);
  const traits = parseTraits(profile.traitsJson);
  const lastSeen = profile.lastSeen ? timestampDate(profile.lastSeen).toLocaleString() : "—";

  return (
    <li className="rounded-lg border border-stone-200">
      <button onClick={onToggle} className="w-full p-3.5 text-left outline-none">
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <span className="flex h-7 w-7 items-center justify-center rounded-full bg-[#f3e6df] text-xs font-semibold text-[#b5563a]">
              {profile.userId.slice(0, 2).toUpperCase()}
            </span>
            <span className="font-medium text-stone-800">{profile.userId}</span>
          </div>
          <div className="flex items-center gap-2.5 text-xs text-stone-500">
            <Badge className="bg-stone-100 text-stone-600">
              {profile.eventCount.toString()} events
            </Badge>
            <span>last seen {lastSeen}</span>
          </div>
        </div>
        {Object.keys(traits).length > 0 && (
          <div className="mt-2.5 flex flex-wrap gap-1.5">
            {Object.entries(traits).map(([k, v]) => (
              <span key={k} className="rounded-md bg-stone-100 px-2 py-0.5 text-xs text-stone-600">
                {k}
                <span className="text-stone-400"> : {formatTrait(v)}</span>
              </span>
            ))}
          </div>
        )}
      </button>
      {open && (
        <div className="border-t border-stone-100 px-3.5 py-3">
          {detail.isLoading && <p className="text-sm text-stone-400">Loading…</p>}
          {detail.data?.profile && (
            <dl className="space-y-1.5 text-xs">
              <div className="flex gap-2">
                <dt className="w-28 shrink-0 font-medium text-stone-500">Linked anon ids</dt>
                <dd className="flex flex-wrap gap-1.5">
                  {detail.data.profile.anonymousIds.length === 0 && (
                    <span className="text-stone-400">none</span>
                  )}
                  {detail.data.profile.anonymousIds.map((a) => (
                    <code key={a} className="rounded bg-stone-100 px-1.5 py-0.5 text-stone-700">
                      {a}
                    </code>
                  ))}
                </dd>
              </div>
              <div className="flex gap-2">
                <dt className="w-28 shrink-0 font-medium text-stone-500">First seen</dt>
                <dd className="text-stone-700">
                  {detail.data.profile.firstSeen
                    ? timestampDate(detail.data.profile.firstSeen).toLocaleString()
                    : "—"}
                </dd>
              </div>
              <div className="flex gap-2">
                <dt className="w-28 shrink-0 font-medium text-stone-500">Profile id</dt>
                <dd>
                  <code className="rounded bg-stone-100 px-1.5 py-0.5 text-stone-700">
                    {detail.data.profile.id}
                  </code>
                </dd>
              </div>
            </dl>
          )}
        </div>
      )}
    </li>
  );
}

function parseTraits(json: string): Record<string, unknown> {
  try {
    const parsed: unknown = JSON.parse(json);
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
  } catch {
    // fall through: malformed traits render as no chips
  }
  return {};
}

function formatTrait(v: unknown): string {
  if (typeof v === "string") return v;
  return JSON.stringify(v) ?? String(v);
}

function SchemasPanel({ tenantId }: { tenantId: string }) {
  const schemas = useEventSchemas(tenantId);

  return (
    <Card title="Event schema catalog">
      {schemas.isLoading && <p className="text-sm text-stone-400">Loading…</p>}
      {schemas.data?.schemas.length === 0 && (
        <p className="rounded-lg border border-dashed border-stone-200 p-4 text-center text-sm text-stone-500">
          No events seen yet — send one through the gateway.
        </p>
      )}
      <ul className="space-y-2.5">
        {schemas.data?.schemas.map((s) => (
          <li key={s.eventName} className="rounded-lg border border-stone-200 p-3.5">
            <div className="flex items-center justify-between">
              <span className="font-medium text-stone-800">{s.eventName}</span>
              <Badge className="bg-[#f3e6df] text-[#b5563a]">{s.seenCount.toString()} seen</Badge>
            </div>
            {s.properties.length > 0 && (
              <div className="mt-2.5 flex flex-wrap gap-1.5">
                {s.properties.map((p) => (
                  <span
                    key={p.name}
                    className="rounded-md bg-stone-100 px-2 py-0.5 text-xs text-stone-600"
                  >
                    {p.name}
                    <span className="text-stone-400"> : {p.type}</span>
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
