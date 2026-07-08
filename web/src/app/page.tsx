"use client";

import { useEffect, useState } from "react";

import { timestampDate } from "@bufbuild/protobuf/wkt";

import { Badge, Button, Card, EmptyState, Input, SkeletonRows, Spinner, useToast } from "@/components/ui";
import { type Profile, type Source, type Tenant, TraitAggregation } from "@/gen/cdp/admin/v1/admin_pb";
import { type Campaign, CampaignStatus, Channel, Trigger } from "@/gen/cdp/campaign/v1/campaign_pb";
import { type Segment, TraitOp } from "@/gen/cdp/segment/v1/segment_pb";
import {
  PROFILES_PAGE_SIZE,
  type SegmentDefinitionInit,
  useAuditLog,
  useCampaigns,
  useFunnel,
  useRetention,
  useComputedTraits,
  useCreateApiKey,
  useCreateCampaign,
  useCreateComputedTrait,
  useCreateSegment,
  useCreateSource,
  useCreateTenant,
  useDeleteCampaign,
  useDeleteComputedTrait,
  useDeleteSegment,
  useDeliveries,
  useEvaluateSegment,
  useEventSchemas,
  useProfile,
  useProfiles,
  useSegmentMembers,
  useSegments,
  useSetCampaignStatus,
  useSources,
  useTenants,
} from "@/lib/api";
import { OnboardingWizard } from "@/components/panels/OnboardingWizard";
import { SettingsPanel } from "@/components/panels/SettingsPanel";
import { type Me, useAuthConfig, useLogin, useLogout, useMe, useSignup } from "@/lib/auth";

const TABS = [
  "Sources & keys",
  "Event catalog",
  "Profiles",
  "Segments",
  "Campaigns",
  "Live",
  "Analytics",
  "Audit",
  "Settings",
] as const;
type Tab = (typeof TABS)[number];

export default function Home() {
  const me = useMe();
  // One-time API key from a just-completed signup, handed to the onboarding wizard.
  const [signupKey, setSignupKey] = useState<string | null>(null);

  if (me.isLoading) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <p className="text-sm text-stone-400">Loading…</p>
      </div>
    );
  }
  if (!me.data) {
    return <LoginScreen onSignup={setSignupKey} />;
  }
  return <Console me={me.data} signupKey={signupKey} />;
}

type LoginMode = "workspace" | "signup" | "operator";

function LoginScreen({ onSignup }: { onSignup: (apiKey: string | null) => void }) {
  const [mode, setMode] = useState<LoginMode>("workspace");
  const login = useLogin(mode === "operator" ? "operator" : "tenant_user");
  const signup = useSignup();
  const authConfig = useAuthConfig();
  const [company, setCompany] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");

  const titles: Record<LoginMode, string> = {
    workspace: "Sign in to your workspace",
    signup: "Create your workspace",
    operator: "Operator sign in",
  };
  const err = mode === "signup" ? signup.error : login.error;
  const pending = mode === "signup" ? signup.isPending : login.isPending;

  return (
    <div className="flex min-h-screen items-center justify-center px-6">
      <div className="w-full max-w-sm">
        <div className="mb-6 flex items-center justify-center gap-2.5">
          <span className="flex h-9 w-9 items-center justify-center rounded-xl bg-[#c96442] text-base font-bold text-white">
            C
          </span>
          <span className="text-lg font-semibold tracking-tight">CDP Console</span>
        </div>
        <Card title={titles[mode]}>
          <form
            className="space-y-3"
            onSubmit={(e) => {
              e.preventDefault();
              if (mode === "signup") {
                signup.mutate(
                  { company: company.trim(), email: email.trim(), password },
                  { onSuccess: (r) => onSignup(r.apiKey ?? null) },
                );
              } else {
                login.mutate({ email: email.trim(), password });
              }
            }}
          >
            {mode === "signup" && (
              <Input
                placeholder="Company / workspace name"
                value={company}
                onChange={(e) => setCompany(e.target.value)}
              />
            )}
            <Input
              type="email"
              placeholder="Email"
              autoComplete="username"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
            <Input
              type="password"
              placeholder={mode === "signup" ? "Password (min 8 characters)" : "Password"}
              autoComplete={mode === "signup" ? "new-password" : "current-password"}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
            <Button
              type="submit"
              className="w-full"
              disabled={
                pending ||
                !email.trim() ||
                !password ||
                (mode === "signup" && (!company.trim() || password.length < 8))
              }
            >
              {pending ? "Working…" : mode === "signup" ? "Create workspace" : "Sign in"}
            </Button>
            {err && <p className="text-xs text-red-600">{String(err.message)}</p>}
          </form>
          {authConfig.data?.oidc && mode !== "signup" && (
            <>
              <div className="my-4 flex items-center gap-3 text-xs text-stone-400">
                <span className="h-px flex-1 bg-stone-200" />
                or
                <span className="h-px flex-1 bg-stone-200" />
              </div>
              <a
                href="/auth/oidc/login"
                className="flex w-full items-center justify-center rounded-lg border border-stone-300 bg-white px-3.5 py-2 text-sm font-medium text-stone-800 transition hover:bg-stone-50"
              >
                Sign in with SSO
              </a>
            </>
          )}
          <div className="mt-4 flex items-center justify-between border-t border-stone-100 pt-3 text-xs">
            {mode === "workspace" ? (
              <button onClick={() => setMode("signup")} className="text-[#b5563a] hover:underline">
                Create a workspace
              </button>
            ) : (
              <button onClick={() => setMode("workspace")} className="text-[#b5563a] hover:underline">
                Sign in to a workspace
              </button>
            )}
            <button
              onClick={() => setMode(mode === "operator" ? "workspace" : "operator")}
              className="text-stone-400 hover:text-stone-600"
            >
              {mode === "operator" ? "Workspace login" : "Operator login"}
            </button>
          </div>
        </Card>
      </div>
    </div>
  );
}

function Console({ me, signupKey }: { me: Me; signupKey: string | null }) {
  const isTenantUser = me.kind === "tenant_user";
  const tenants = useTenants(!isTenantUser);
  const logout = useLogout(me.kind);
  const [selected, setSelected] = useState<string | null>(null);
  const [tab, setTab] = useState<Tab>("Sources & keys");
  // Onboarding: shown right after signup (carrying the one-time key), or for
  // tenant users whose catalog is still empty.
  const schemas = useEventSchemas(isTenantUser ? me.tenantId : undefined);
  const [onboardingDone, setOnboardingDone] = useState(false);
  const showOnboarding =
    isTenantUser &&
    !onboardingDone &&
    (signupKey !== null || (schemas.data !== undefined && schemas.data.schemas.length === 0));
  const selectedTenant: Tenant | null = isTenantUser
    ? ({ id: me.tenantId ?? "", name: me.tenantName ?? "Workspace", slug: me.tenantSlug ?? "" } as Tenant)
    : (tenants.data?.tenants.find((t) => t.id === selected) ?? null);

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
          <div className="flex items-center gap-3">
            {isTenantUser && (
              <Badge className="bg-[#f3e6df] text-[#b5563a]">{me.tenantName}</Badge>
            )}
            <span className="text-xs text-stone-500">{me.email}</span>
            <button
              onClick={() => logout.mutate()}
              className="text-xs text-stone-400 underline-offset-2 hover:text-[#b5563a] hover:underline"
            >
              Sign out
            </button>
          </div>
        </div>
      </header>

      <main
        className={`mx-auto grid max-w-6xl grid-cols-1 gap-6 px-6 py-8 ${
          isTenantUser ? "" : "md:grid-cols-[260px_1fr]"
        }`}
      >
        {!isTenantUser && (
          <WorkspaceSidebar
            tenants={tenants.data?.tenants ?? []}
            loading={tenants.isLoading}
            selected={selected}
            onSelect={setSelected}
          />
        )}
        <div className="space-y-6">
          {showOnboarding && selectedTenant && (
            <OnboardingWizard
              tenantId={selectedTenant.id}
              initialKey={signupKey}
              onDone={() => setOnboardingDone(true)}
            />
          )}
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
              {tab === "Profiles" && (
                <>
                  <ProfilesPanel tenantId={selectedTenant.id} />
                  <ComputedTraitsPanel tenantId={selectedTenant.id} />
                </>
              )}
              {tab === "Segments" && <SegmentsPanel tenantId={selectedTenant.id} />}
              {tab === "Campaigns" && <CampaignsPanel tenantId={selectedTenant.id} />}
              {tab === "Live" && <LivePanel tenantId={selectedTenant.id} />}
              {tab === "Analytics" && <AnalyticsPanel tenantId={selectedTenant.id} />}
              {tab === "Audit" && <AuditPanel tenantId={selectedTenant.id} />}
              {tab === "Settings" && <SettingsPanel tenantId={selectedTenant.id} />}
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
      {sources.isLoading && <SkeletonRows rows={2} />}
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
  const toast = useToast();
  const [secret, setSecret] = useState<string | null>(null);

  return (
    <li className="rounded-lg border border-stone-200 p-3.5">
      <div className="flex items-center justify-between gap-3">
        <div className="flex items-center gap-2.5">
          <span className="font-medium text-stone-800">{source.name}</span>
          <Badge className="bg-stone-100 text-stone-600 font-mono">{source.kind}</Badge>
        </div>
        <Button
          variant="secondary"
          onClick={() =>
            createKey.mutate(source.id, {
              onSuccess: (r) => {
                setSecret(r.apiKey?.secret ?? "");
                toast.push("API key minted");
              },
              onError: (e) => toast.push(String(e), "error"),
            })
          }
          disabled={createKey.isPending}
        >
          {createKey.isPending ? <Spinner /> : "New API key"}
        </Button>
      </div>
      {secret && (
        <div className="mt-3 rounded-lg border border-amber-300 bg-amber-50 p-3">
          <p className="text-xs font-medium text-amber-800">
            Copy this key now — it is shown only once.
          </p>
          <code className="mt-1.5 block break-all rounded bg-white px-2 py-1.5 font-mono text-xs text-stone-800">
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
      {profiles.isLoading && <SkeletonRows rows={4} />}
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

function AnalyticsPanel({ tenantId }: { tenantId: string }) {
  const schemas = useEventSchemas(tenantId);
  const [steps, setSteps] = useState<string[]>(["page_viewed", "checkout_started"]);
  const [ranSteps, setRanSteps] = useState<string[]>([]);
  const funnel = useFunnel(tenantId, ranSteps, ranSteps.length >= 2);
  const retention = useRetention(tenantId);
  const eventNames = schemas.data?.schemas.map((s) => s.eventName) ?? [];
  const maxUsers = Number(funnel.data?.steps[0]?.users ?? 0n);

  return (
    <div className="space-y-6">
      <Card title="Funnel — ordered conversion (last 30 days, 24h window)">
        <div className="flex flex-wrap items-center gap-2">
          {steps.map((s, i) => (
            <span key={i} className="flex items-center gap-1">
              {i > 0 && <span className="text-stone-300">→</span>}
              <Input
                className="max-w-44"
                list="event-names"
                placeholder={`step ${i + 1} event`}
                value={s}
                onChange={(e) => setSteps(steps.map((v, j) => (j === i ? e.target.value : v)))}
              />
              {steps.length > 2 && (
                <button
                  onClick={() => setSteps(steps.filter((_, j) => j !== i))}
                  className="text-xs text-stone-400 hover:text-red-600"
                >
                  ×
                </button>
              )}
            </span>
          ))}
          <datalist id="event-names">
            {eventNames.map((n) => (
              <option key={n} value={n} />
            ))}
          </datalist>
          {steps.length < 8 && (
            <Button variant="secondary" onClick={() => setSteps([...steps, ""])}>
              + Step
            </Button>
          )}
          <Button
            onClick={() => setRanSteps(steps.map((s) => s.trim()).filter(Boolean))}
            disabled={steps.filter((s) => s.trim()).length < 2 || funnel.isFetching}
          >
            {funnel.isFetching ? "Running…" : "Run funnel"}
          </Button>
        </div>

        {funnel.error && <p className="mt-3 text-xs text-red-600">{String(funnel.error)}</p>}
        {funnel.data && (
          <div className="mt-5 space-y-3">
            {funnel.data.steps.map((s, i) => {
              const users = Number(s.users);
              const width = maxUsers > 0 ? Math.max((users / maxUsers) * 100, users > 0 ? 2 : 0) : 0;
              return (
                <div key={i} title={`${s.eventName}: ${users} users`}>
                  <div className="mb-1 flex items-baseline justify-between text-xs">
                    <span className="font-medium text-stone-700">
                      {i + 1}. {s.eventName}
                    </span>
                    <span className="text-stone-500">
                      {users} users
                      {i > 0 && ` · ${(s.conversion * 100).toFixed(0)}% of step 1`}
                    </span>
                  </div>
                  <div className="h-5 rounded-r bg-stone-100">
                    <div
                      className="h-5 rounded-r bg-[#c96442] transition-all"
                      style={{ width: `${width}%` }}
                    />
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </Card>

      <Card title="Retention — daily cohorts (first seen → active again)">
        {retention.isLoading && <SkeletonRows rows={3} />}
        {retention.data?.cohorts.length === 0 && (
          <p className="rounded-lg border border-dashed border-stone-200 p-4 text-center text-sm text-stone-500">
            No cohorts yet — retention fills in as identified users return on later days.
          </p>
        )}
        {retention.data && retention.data.cohorts.length > 0 && (
          <div className="overflow-x-auto">
            <table className="w-full border-separate border-spacing-0.5 text-xs">
              <thead>
                <tr className="text-stone-500">
                  <th className="px-2 py-1 text-left font-medium">Cohort</th>
                  <th className="px-2 py-1 text-right font-medium">Users</th>
                  {retention.data.cohorts[0].retained.map((_, d) => (
                    <th key={d} className="px-1 py-1 text-center font-medium">
                      d{d}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {retention.data.cohorts.map((c) => {
                  const size = Number(c.size);
                  return (
                    <tr key={String(c.cohortDate?.seconds ?? Math.random())}>
                      <td className="whitespace-nowrap px-2 py-1 text-stone-700">
                        {c.cohortDate ? timestampDate(c.cohortDate).toLocaleDateString() : ""}
                      </td>
                      <td className="px-2 py-1 text-right text-stone-500">{size}</td>
                      {c.retained.map((r, d) => {
                        const users = Number(r);
                        const frac = size > 0 ? users / size : 0;
                        return (
                          <td
                            key={d}
                            title={`day ${d}: ${users} of ${size} (${(frac * 100).toFixed(0)}%)`}
                            className="min-w-9 rounded px-1 py-1 text-center text-stone-800"
                            style={{ backgroundColor: `rgba(201, 100, 66, ${0.75 * frac})` }}
                          >
                            {users > 0 ? users : ""}
                          </td>
                        );
                      })}
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}

const CHANNEL_LABELS: Record<number, string> = {
  [Channel.WEBHOOK]: "webhook",
  [Channel.EMAIL]: "email",
  [Channel.SMS]: "sms",
  [Channel.PUSH]: "push",
};

function CampaignsPanel({ tenantId }: { tenantId: string }) {
  const campaigns = useCampaigns(tenantId);
  const segments = useSegments(tenantId);
  const deliveries = useDeliveries(tenantId);
  const segName = (id: string) =>
    segments.data?.segments.find((s) => s.id === id)?.name ?? id.slice(0, 8);

  return (
    <div className="space-y-6">
      <Card title="Campaigns">
        {campaigns.isLoading && <SkeletonRows rows={3} />}
        {campaigns.data?.campaigns.length === 0 && (
          <EmptyState>
            No campaigns yet — create one below; it fires when users enter or exit a segment.
          </EmptyState>
        )}
        <ul className="space-y-2.5">
          {campaigns.data?.campaigns.map((c) => (
            <CampaignRow key={c.id} campaign={c} tenantId={tenantId} segmentName={segName(c.segmentId)} />
          ))}
        </ul>
      </Card>
      <CampaignBuilder tenantId={tenantId} />
      <Card title="Recent deliveries">
        {deliveries.data?.deliveries.length === 0 && (
          <p className="text-sm text-stone-500">No deliveries yet.</p>
        )}
        <ul className="space-y-1.5">
          {deliveries.data?.deliveries.map((d) => (
            <li key={d.id} className="flex flex-wrap items-baseline gap-2 rounded-lg border border-stone-200 px-3.5 py-2 text-sm">
              <span className="text-xs tabular-nums text-stone-400">
                {d.createdAt ? timestampDate(d.createdAt).toLocaleTimeString() : ""}
              </span>
              <Badge
                className={
                  d.status === "sent"
                    ? "bg-green-50 text-green-700"
                    : d.status === "skipped"
                      ? "bg-stone-100 text-stone-600"
                      : "bg-red-50 text-red-700"
                }
              >
                {d.status}
              </Badge>
              <span className="font-medium text-stone-800">{d.campaignName}</span>
              <span className="text-xs text-stone-500">
                → {d.userId} via {CHANNEL_LABELS[d.channel]}
              </span>
              {d.detail && (
                <span className="w-full truncate text-xs text-stone-500">{d.detail}</span>
              )}
            </li>
          ))}
        </ul>
      </Card>
    </div>
  );
}

function CampaignRow({
  campaign,
  tenantId,
  segmentName,
}: {
  campaign: Campaign;
  tenantId: string;
  segmentName: string;
}) {
  const setStatus = useSetCampaignStatus(tenantId);
  const remove = useDeleteCampaign(tenantId);
  const active = campaign.status === CampaignStatus.ACTIVE;

  return (
    <li className="rounded-lg border border-stone-200 p-3.5">
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2.5">
            <span className="font-medium text-stone-800">{campaign.name}</span>
            <Badge className={active ? "bg-green-50 text-green-700" : "bg-stone-100 text-stone-600"}>
              {active ? "active" : "paused"}
            </Badge>
          </div>
          <p className="mt-1 text-xs text-stone-500">
            when a user {campaign.trigger === Trigger.ON_ENTER ? "enters" : "exits"}{" "}
            <span className="font-medium text-stone-700">{segmentName}</span> →{" "}
            {CHANNEL_LABELS[campaign.channel]}
            {campaign.cooldownHours > 0 && `, max once per ${campaign.cooldownHours}h`}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <Button
            variant="secondary"
            disabled={setStatus.isPending}
            onClick={() =>
              setStatus.mutate({
                campaignId: campaign.id,
                status: active ? CampaignStatus.PAUSED : CampaignStatus.ACTIVE,
              })
            }
          >
            {active ? "Pause" : "Resume"}
          </Button>
          <Button
            variant="secondary"
            className="text-red-600"
            disabled={remove.isPending}
            onClick={() => remove.mutate(campaign.id)}
          >
            Delete
          </Button>
        </div>
      </div>
      <p className="mt-2 rounded bg-stone-50 px-2 py-1 text-xs text-stone-600">
        {campaign.subject && <span className="font-medium">{campaign.subject} — </span>}
        {campaign.body}
      </p>
    </li>
  );
}

function CampaignBuilder({ tenantId }: { tenantId: string }) {
  const segments = useSegments(tenantId);
  const create = useCreateCampaign(tenantId);
  const [name, setName] = useState("");
  const [segmentId, setSegmentId] = useState("");
  const [trigger, setTrigger] = useState<number>(Trigger.ON_ENTER);
  const [channel, setChannel] = useState<number>(Channel.EMAIL);
  const [webhookUrl, setWebhookUrl] = useState("");
  const [subject, setSubject] = useState("");
  const [body, setBody] = useState("");
  const [cooldown, setCooldown] = useState(24);

  const submit = () =>
    create.mutate(
      {
        name: name.trim(),
        segmentId,
        trigger,
        channel,
        configJson: channel === Channel.WEBHOOK ? JSON.stringify({ url: webhookUrl.trim() }) : "{}",
        subject: subject.trim(),
        body: body.trim(),
        cooldownHours: cooldown,
      },
      { onSuccess: () => { setName(""); setSubject(""); setBody(""); setWebhookUrl(""); } },
    );

  return (
    <Card title="New campaign">
      <div className="space-y-3">
        <div className="flex flex-wrap gap-2">
          <Input
            className="max-w-56"
            placeholder="Campaign name"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <label className="flex items-center gap-1.5 text-xs text-stone-600">
            when a user
            <select
              value={trigger}
              onChange={(e) => setTrigger(Number(e.target.value))}
              className="rounded-lg border border-stone-300 bg-white px-2 py-2 text-sm outline-none"
            >
              <option value={Trigger.ON_ENTER}>enters</option>
              <option value={Trigger.ON_EXIT}>exits</option>
            </select>
            <select
              value={segmentId}
              onChange={(e) => setSegmentId(e.target.value)}
              className="rounded-lg border border-stone-300 bg-white px-2 py-2 text-sm outline-none"
            >
              <option value="">select segment…</option>
              {segments.data?.segments.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </select>
            send via
            <select
              value={channel}
              onChange={(e) => setChannel(Number(e.target.value))}
              className="rounded-lg border border-stone-300 bg-white px-2 py-2 text-sm outline-none"
            >
              <option value={Channel.EMAIL}>email</option>
              <option value={Channel.SMS}>sms</option>
              <option value={Channel.PUSH}>push</option>
              <option value={Channel.WEBHOOK}>webhook</option>
            </select>
          </label>
        </div>
        {channel === Channel.WEBHOOK && (
          <Input
            placeholder="Webhook URL, e.g. https://hooks.example.com/cdp"
            value={webhookUrl}
            onChange={(e) => setWebhookUrl(e.target.value)}
          />
        )}
        <Input
          placeholder="Subject (optional)"
          value={subject}
          onChange={(e) => setSubject(e.target.value)}
        />
        <textarea
          placeholder={"Message — templates work: Hi {{.Traits.email}}, welcome to {{.Segment}}!"}
          value={body}
          onChange={(e) => setBody(e.target.value)}
          rows={3}
          className="w-full rounded-lg border border-stone-300 bg-white px-3 py-2 text-sm text-stone-900 outline-none transition placeholder:text-stone-400 focus:border-[#c96442] focus:ring-2 focus:ring-[#c96442]/20"
        />
        <div className="flex flex-wrap items-center gap-2 border-t border-stone-100 pt-3">
          <label className="flex items-center gap-1.5 text-xs text-stone-600">
            max once per
            <Input
              className="max-w-16"
              type="number"
              min={1}
              value={cooldown}
              onChange={(e) => setCooldown(Number(e.target.value) || 24)}
            />
            hours per user
          </label>
          <div className="flex-1" />
          <Button
            onClick={submit}
            disabled={
              create.isPending ||
              !name.trim() ||
              !segmentId ||
              !body.trim() ||
              (channel === Channel.WEBHOOK && !webhookUrl.trim())
            }
          >
            {create.isPending ? "Creating…" : "Create campaign"}
          </Button>
        </div>
        {create.error && <p className="text-xs text-red-600">{String(create.error)}</p>}
      </div>
    </Card>
  );
}

type LiveEvent = {
  type: string;
  name?: string;
  event_id: string;
  user_id?: string;
  anonymous_id?: string;
  properties?: Record<string, unknown>;
  received_at: string;
};

function LivePanel({ tenantId }: { tenantId: string }) {
  const [events, setEvents] = useState<LiveEvent[]>([]);
  const [paused, setPaused] = useState(false);
  const [connected, setConnected] = useState(false);

  useEffect(() => {
    if (paused) return;
    const es = new EventSource(`/live/events?tenant_id=${tenantId}`);
    es.onopen = () => setConnected(true);
    es.onerror = () => setConnected(false);
    es.onmessage = (m) => {
      try {
        const ev = JSON.parse(m.data) as LiveEvent;
        setEvents((prev) => [ev, ...prev].slice(0, 50));
      } catch {
        // ignore malformed frames
      }
    };
    return () => {
      es.close();
      setConnected(false);
    };
  }, [tenantId, paused]);

  return (
    <Card
      title="Live events"
      actions={
        <div className="flex items-center gap-2.5">
          <span className="flex items-center gap-1.5 text-xs text-stone-500">
            <span
              className={`h-2 w-2 rounded-full ${connected ? "bg-green-500" : "bg-stone-300"}`}
            />
            {connected ? "streaming" : paused ? "paused" : "connecting…"}
          </span>
          <Button variant="secondary" onClick={() => setPaused(!paused)}>
            {paused ? "Resume" : "Pause"}
          </Button>
        </div>
      }
    >
      {events.length === 0 && (
        <p className="rounded-lg border border-dashed border-stone-200 p-4 text-center text-sm text-stone-500">
          Waiting for events — anything ingested for this workspace appears here instantly.
        </p>
      )}
      <ul className="space-y-2">
        {events.map((e) => (
          <li
            key={e.event_id}
            className="flex flex-wrap items-baseline gap-2 rounded-lg border border-stone-200 px-3.5 py-2 text-sm"
          >
            <span className="text-xs tabular-nums text-stone-400">
              {new Date(e.received_at).toLocaleTimeString()}
            </span>
            <Badge
              className={
                e.type === "identify"
                  ? "bg-amber-50 text-amber-800"
                  : "bg-[#f3e6df] text-[#b5563a]"
              }
            >
              {e.type}
            </Badge>
            {e.name && <span className="font-medium text-stone-800">{e.name}</span>}
            <span className="text-xs text-stone-500">
              {e.user_id ? `user ${e.user_id}` : e.anonymous_id ? `anon ${e.anonymous_id}` : ""}
            </span>
            {e.properties && Object.keys(e.properties).length > 0 && (
              <code className="ml-auto max-w-full overflow-x-auto rounded bg-stone-50 px-1.5 py-0.5 text-xs text-stone-600">
                {JSON.stringify(e.properties)}
              </code>
            )}
          </li>
        ))}
      </ul>
    </Card>
  );
}

const AGG_LABELS: Record<number, string> = {
  [TraitAggregation.COUNT]: "count",
  [TraitAggregation.SUM]: "sum",
  [TraitAggregation.MIN]: "min",
  [TraitAggregation.MAX]: "max",
};

function ComputedTraitsPanel({ tenantId }: { tenantId: string }) {
  const traits = useComputedTraits(tenantId);
  const create = useCreateComputedTrait(tenantId);
  const remove = useDeleteComputedTrait(tenantId);
  const [name, setName] = useState("");
  const [eventName, setEventName] = useState("");
  const [aggregation, setAggregation] = useState<number>(TraitAggregation.SUM);
  const [property, setProperty] = useState("");
  const [windowDays, setWindowDays] = useState(0);

  return (
    <Card title="Computed traits">
      <p className="mb-3 text-xs text-stone-500">
        Rollups over event history, refreshed every minute onto profile traits — segments can
        filter on them like any other trait.
      </p>
      <ul className="space-y-2">
        {traits.data?.computedTraits.map((t) => (
          <li
            key={t.id}
            className="flex items-center justify-between gap-3 rounded-lg border border-stone-200 px-3.5 py-2.5"
          >
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span className="font-medium text-stone-800">{t.name}</span>
              <span className="text-stone-400">=</span>
              <Badge className="bg-[#f3e6df] text-[#b5563a]">
                {AGG_LABELS[t.aggregation]}
                {t.aggregation !== TraitAggregation.COUNT && `(${t.property})`}
              </Badge>
              <span className="text-xs text-stone-500">
                over {t.eventName}
                {t.windowDays > 0 ? `, last ${t.windowDays}d` : ""}
              </span>
            </div>
            <button
              onClick={() => remove.mutate(t.id)}
              className="text-xs text-stone-400 hover:text-red-600"
            >
              remove
            </button>
          </li>
        ))}
      </ul>

      <div className="mt-4 flex flex-wrap items-center gap-2 border-t border-stone-100 pt-4">
        <Input
          className="max-w-36"
          placeholder="trait, e.g. total_spend"
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <select
          value={aggregation}
          onChange={(e) => setAggregation(Number(e.target.value))}
          className="rounded-lg border border-stone-300 bg-white px-2 py-2 text-sm outline-none"
        >
          {[
            TraitAggregation.COUNT,
            TraitAggregation.SUM,
            TraitAggregation.MIN,
            TraitAggregation.MAX,
          ].map((a) => (
            <option key={a} value={a}>
              {AGG_LABELS[a]}
            </option>
          ))}
        </select>
        {aggregation !== TraitAggregation.COUNT && (
          <Input
            className="max-w-36"
            placeholder="property, e.g. cart_value"
            value={property}
            onChange={(e) => setProperty(e.target.value)}
          />
        )}
        <label className="flex items-center gap-1.5 text-xs text-stone-600">
          over
          <Input
            className="max-w-40"
            placeholder="event name"
            value={eventName}
            onChange={(e) => setEventName(e.target.value)}
          />
          within
          <Input
            className="max-w-16"
            type="number"
            min={0}
            value={windowDays}
            onChange={(e) => setWindowDays(Number(e.target.value) || 0)}
          />
          days (0 = ever)
        </label>
        <Button
          onClick={() =>
            create.mutate(
              { name: name.trim(), eventName: eventName.trim(), aggregation, property: property.trim(), windowDays },
              { onSuccess: () => { setName(""); setEventName(""); setProperty(""); setWindowDays(0); } },
            )
          }
          disabled={
            create.isPending ||
            !name.trim() ||
            !eventName.trim() ||
            (aggregation !== TraitAggregation.COUNT && !property.trim())
          }
        >
          {create.isPending ? "Adding…" : "Add computed trait"}
        </Button>
      </div>
      {create.error && <p className="mt-2 text-xs text-red-600">{String(create.error)}</p>}
    </Card>
  );
}

const OP_LABELS: Record<TraitOp, string> = {
  [TraitOp.UNSPECIFIED]: "?",
  [TraitOp.EQ]: "=",
  [TraitOp.NEQ]: "≠",
  [TraitOp.CONTAINS]: "contains",
  [TraitOp.GT]: ">",
  [TraitOp.LT]: "<",
  [TraitOp.EXISTS]: "exists",
};

type TraitRule = { trait: string; op: TraitOp; value: string };
type EventRule = { eventName: string; minCount: number; withinDays: number; negate: boolean };

function SegmentsPanel({ tenantId }: { tenantId: string }) {
  const segments = useSegments(tenantId);
  const [openId, setOpenId] = useState<string | null>(null);

  return (
    <div className="space-y-6">
      <Card title="Segments">
        {segments.isLoading && <SkeletonRows rows={3} />}
        {segments.data?.segments.length === 0 && (
          <EmptyState>
            No segments yet — define one below; membership recomputes every minute.
          </EmptyState>
        )}
        <ul className="space-y-2.5">
          {segments.data?.segments.map((s) => (
            <SegmentRow
              key={s.id}
              segment={s}
              tenantId={tenantId}
              open={openId === s.id}
              onToggle={() => setOpenId(openId === s.id ? null : s.id)}
            />
          ))}
        </ul>
      </Card>
      <SegmentBuilder tenantId={tenantId} />
    </div>
  );
}

function SegmentRow({
  segment,
  tenantId,
  open,
  onToggle,
}: {
  segment: Segment;
  tenantId: string;
  open: boolean;
  onToggle: () => void;
}) {
  const evaluate = useEvaluateSegment(tenantId);
  const remove = useDeleteSegment(tenantId);
  const toast = useToast();
  const members = useSegmentMembers(tenantId, open ? segment.id : null);
  const evaluated = segment.lastEvaluatedAt
    ? timestampDate(segment.lastEvaluatedAt).toLocaleString()
    : "never";

  return (
    <li className="rounded-lg border border-stone-200 p-3.5">
      <div className="flex items-center justify-between gap-3">
        <button onClick={onToggle} className="min-w-0 flex-1 text-left outline-none">
          <div className="flex items-center gap-2.5">
            <span className="font-medium text-stone-800">{segment.name}</span>
            <Badge className="bg-[#f3e6df] text-[#b5563a]">
              {segment.memberCount.toString()} members
            </Badge>
          </div>
          {segment.description && (
            <p className="mt-0.5 text-xs text-stone-500">{segment.description}</p>
          )}
        </button>
        <div className="flex shrink-0 items-center gap-2">
          <span className="text-xs text-stone-400">evaluated {evaluated}</span>
          <Button
            variant="secondary"
            onClick={() =>
              evaluate.mutate(segment.id, {
                onSuccess: (r) => toast.push(`Evaluated — ${r.memberCount} members`),
                onError: (e) => toast.push(String(e), "error"),
              })
            }
            disabled={evaluate.isPending}
          >
            {evaluate.isPending ? <Spinner /> : "Evaluate now"}
          </Button>
          <Button
            variant="secondary"
            className="text-red-600"
            onClick={() =>
              remove.mutate(segment.id, { onSuccess: () => toast.push("Segment deleted") })
            }
            disabled={remove.isPending}
          >
            Delete
          </Button>
        </div>
      </div>

      <div className="mt-2.5 flex flex-wrap gap-1.5">
        {segment.definition?.traitConditions.map((tc, i) => (
          <span
            key={`t${i}`}
            className="rounded-md bg-stone-100 px-2 py-0.5 text-xs text-stone-600"
          >
            {tc.trait} {OP_LABELS[tc.op]}
            {tc.op !== TraitOp.EXISTS && <span className="text-stone-400"> {tc.value}</span>}
          </span>
        ))}
        {segment.definition?.eventConditions.map((ec, i) => (
          <span
            key={`e${i}`}
            className="rounded-md bg-amber-50 px-2 py-0.5 text-xs text-amber-800"
          >
            {ec.negate ? "did not " : "did "}
            {ec.eventName} ≥{ec.minCount || 1}
            {ec.withinDays > 0 ? ` in ${ec.withinDays}d` : ""}
          </span>
        ))}
      </div>

      {evaluate.error && <p className="mt-2 text-xs text-red-600">{String(evaluate.error)}</p>}
      {open && (
        <div className="mt-3 border-t border-stone-100 pt-3">
          {members.isLoading && <p className="text-sm text-stone-400">Loading members…</p>}
          {members.data?.userIds.length === 0 && (
            <p className="text-xs text-stone-500">No members in the last evaluation.</p>
          )}
          <div className="flex flex-wrap gap-1.5">
            {members.data?.userIds.map((u) => (
              <code key={u} className="rounded bg-stone-100 px-1.5 py-0.5 text-xs text-stone-700">
                {u}
              </code>
            ))}
          </div>
        </div>
      )}
    </li>
  );
}

function SegmentBuilder({ tenantId }: { tenantId: string }) {
  const create = useCreateSegment(tenantId);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [traits, setTraits] = useState<TraitRule[]>([]);
  const [events, setEvents] = useState<EventRule[]>([]);

  const submit = () => {
    const definition: SegmentDefinitionInit = {
      traitConditions: traits.filter((t) => t.trait.trim() !== ""),
      eventConditions: events.filter((e) => e.eventName.trim() !== ""),
    };
    create.mutate(
      { name: name.trim(), description: description.trim(), definition },
      {
        onSuccess: () => {
          setName("");
          setDescription("");
          setTraits([]);
          setEvents([]);
        },
      },
    );
  };

  return (
    <Card title="New segment">
      <div className="space-y-3">
        <div className="flex flex-wrap gap-2">
          <Input
            className="flex-1"
            placeholder="Segment name"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <Input
            className="flex-[2]"
            placeholder="Description (optional)"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
          />
        </div>

        <div className="space-y-2">
          {traits.map((t, i) => (
            <div key={i} className="flex flex-wrap items-center gap-2">
              <Input
                className="max-w-40"
                placeholder="trait, e.g. plan"
                value={t.trait}
                onChange={(e) => setTraits(patch(traits, i, { trait: e.target.value }))}
              />
              <select
                value={t.op}
                onChange={(e) =>
                  setTraits(patch(traits, i, { op: Number(e.target.value) as TraitOp }))
                }
                className="rounded-lg border border-stone-300 bg-white px-2 py-2 text-sm outline-none"
              >
                {[
                  TraitOp.EQ,
                  TraitOp.NEQ,
                  TraitOp.CONTAINS,
                  TraitOp.GT,
                  TraitOp.LT,
                  TraitOp.EXISTS,
                ].map((op) => (
                  <option key={op} value={op}>
                    {OP_LABELS[op]}
                  </option>
                ))}
              </select>
              {t.op !== TraitOp.EXISTS && (
                <Input
                  className="max-w-40"
                  placeholder="value"
                  value={t.value}
                  onChange={(e) => setTraits(patch(traits, i, { value: e.target.value }))}
                />
              )}
              <button
                onClick={() => setTraits(traits.filter((_, j) => j !== i))}
                className="text-xs text-stone-400 hover:text-red-600"
              >
                remove
              </button>
            </div>
          ))}
          {events.map((ev, i) => (
            <div key={i} className="flex flex-wrap items-center gap-2">
              <label className="flex items-center gap-1.5 text-xs text-stone-600">
                <input
                  type="checkbox"
                  checked={ev.negate}
                  onChange={(e) => setEvents(patch(events, i, { negate: e.target.checked }))}
                />
                did not
              </label>
              <Input
                className="max-w-44"
                placeholder="event, e.g. checkout"
                value={ev.eventName}
                onChange={(e) => setEvents(patch(events, i, { eventName: e.target.value }))}
              />
              <label className="flex items-center gap-1.5 text-xs text-stone-600">
                at least
                <Input
                  className="max-w-16"
                  type="number"
                  min={1}
                  value={ev.minCount}
                  onChange={(e) =>
                    setEvents(patch(events, i, { minCount: Number(e.target.value) || 1 }))
                  }
                />
                times, within
                <Input
                  className="max-w-16"
                  type="number"
                  min={0}
                  value={ev.withinDays}
                  onChange={(e) =>
                    setEvents(patch(events, i, { withinDays: Number(e.target.value) || 0 }))
                  }
                />
                days (0 = ever)
              </label>
              <button
                onClick={() => setEvents(events.filter((_, j) => j !== i))}
                className="text-xs text-stone-400 hover:text-red-600"
              >
                remove
              </button>
            </div>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-2 border-t border-stone-100 pt-3">
          <Button
            variant="secondary"
            onClick={() => setTraits([...traits, { trait: "", op: TraitOp.EQ, value: "" }])}
          >
            + Trait rule
          </Button>
          <Button
            variant="secondary"
            onClick={() =>
              setEvents([...events, { eventName: "", minCount: 1, withinDays: 0, negate: false }])
            }
          >
            + Behavior rule
          </Button>
          <div className="flex-1" />
          <Button
            onClick={submit}
            disabled={create.isPending || !name.trim() || traits.length + events.length === 0}
          >
            {create.isPending ? "Creating…" : "Create segment"}
          </Button>
        </div>
        {create.error && <p className="text-xs text-red-600">{String(create.error)}</p>}
      </div>
    </Card>
  );
}

function patch<T>(arr: T[], i: number, update: Partial<T>): T[] {
  return arr.map((item, j) => (j === i ? { ...item, ...update } : item));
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

function AuditPanel({ tenantId }: { tenantId: string }) {
  const audit = useAuditLog(tenantId);
  return (
    <Card title="Audit log">
      {audit.isLoading && <SkeletonRows rows={5} />}
      {audit.data?.entries.length === 0 && (
        <EmptyState>No recorded actions yet — mutations appear here as they happen.</EmptyState>
      )}
      <ul className="divide-y divide-stone-100">
        {audit.data?.entries.map((e, i) => (
          <li key={i} className="flex flex-wrap items-baseline gap-x-2.5 gap-y-1 py-2 text-sm">
            <span className="w-40 shrink-0 text-xs tabular-nums text-stone-400">
              {e.at ? timestampDate(e.at).toLocaleString() : ""}
            </span>
            <Badge className="bg-[#f3e6df] font-mono text-[#b5563a]">{e.action}</Badge>
            {e.entity && <span className="font-medium text-stone-800">{e.entity}</span>}
            <span className="ml-auto text-xs text-stone-500">
              {e.actor}
              <span className="text-stone-400"> · {e.actorKind === "operator" ? "operator" : "user"}</span>
            </span>
          </li>
        ))}
      </ul>
    </Card>
  );
}

function SchemasPanel({ tenantId }: { tenantId: string }) {
  const schemas = useEventSchemas(tenantId);

  return (
    <Card title="Event schema catalog">
      {schemas.isLoading && <SkeletonRows rows={4} />}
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
