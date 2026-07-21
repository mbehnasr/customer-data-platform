"use client";

import { type ComponentType, useState } from "react";

import {
  Activity,
  BarChart3,
  BookOpen,
  KeyRound,
  LayoutDashboard,
  LineChart,
  Megaphone,
  Route,
  ScrollText,
  Settings,
  Users,
} from "lucide-react";

import { AnalyticsPanel } from "@/components/panels/AnalyticsPanel";
import { AuditPanel } from "@/components/panels/AuditPanel";
import { CampaignsPanel } from "@/components/panels/CampaignsPanel";
import { ComputedTraitsPanel } from "@/components/panels/ComputedTraitsPanel";
import { OverviewPanel } from "@/components/panels/OverviewPanel";
import { JourneysPanel } from "@/components/panels/JourneysPanel";
import { LivePanel } from "@/components/panels/LivePanel";
import { OnboardingWizard } from "@/components/panels/OnboardingWizard";
import { ProfilesPanel } from "@/components/panels/ProfilesPanel";
import { SchemasPanel } from "@/components/panels/SchemasPanel";
import { SegmentsPanel } from "@/components/panels/SegmentsPanel";
import { SettingsPanel } from "@/components/panels/SettingsPanel";
import { SourcesPanel } from "@/components/panels/SourcesPanel";
import { ThemeToggle } from "@/components/theme";
import { FadeIn } from "@/components/motion";
import { Badge, Button, Card, Input } from "@/components/ui";
import { type Tenant } from "@/gen/cdp/admin/v1/admin_pb";
import { useCreateTenant, useEventSchemas, useTenants } from "@/lib/api";
import { type Me, useAuthConfig, useLogin, useLogout, useMe, useSignup } from "@/lib/auth";

const TABS = [
  "Overview",
  "Sources & keys",
  "Event catalog",
  "Profiles",
  "Segments",
  "Campaigns",
  "Journeys",
  "Live",
  "Analytics",
  "Audit",
  "Settings",
] as const;
type Tab = (typeof TABS)[number];

// One icon per tab — the console shipped with none, which is the main reason
// it read as plain. Icons are paired with labels, never used alone.
const TAB_ICONS: Record<Tab, ComponentType<{ className?: string; strokeWidth?: number }>> = {
  Overview: LayoutDashboard,
  "Sources & keys": KeyRound,
  "Event catalog": BookOpen,
  Profiles: Users,
  Segments: BarChart3,
  Campaigns: Megaphone,
  Journeys: Route,
  Live: Activity,
  Analytics: LineChart,
  Audit: ScrollText,
  Settings: Settings,
};

export default function Home() {
  const me = useMe();
  // One-time API key from a just-completed signup, handed to the onboarding wizard.
  const [signupKey, setSignupKey] = useState<string | null>(null);

  if (me.isLoading) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <p className="text-sm text-ink-4">Loading…</p>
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
          <span className="flex h-9 w-9 items-center justify-center rounded-xl bg-brand text-base font-bold text-white">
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
            {err && <p className="text-xs text-danger-fg">{String(err.message)}</p>}
          </form>
          {authConfig.data?.oidc && mode !== "signup" && (
            <>
              <div className="my-4 flex items-center gap-3 text-xs text-ink-4">
                <span className="h-px flex-1 bg-surface-3" />
                or
                <span className="h-px flex-1 bg-surface-3" />
              </div>
              <div className="space-y-2">
                {(authConfig.data.idps ?? []).map((idp) => (
                  <a
                    key={idp}
                    href={`/auth/oidc/login?idp=${encodeURIComponent(idp)}`}
                    className="flex w-full items-center justify-center rounded-lg border border-line-3 bg-surface px-3.5 py-2 text-sm font-medium text-ink transition hover:bg-surface-2"
                  >
                    Continue with {idp.charAt(0).toUpperCase() + idp.slice(1)}
                  </a>
                ))}
                <a
                  href="/auth/oidc/login"
                  className="flex w-full items-center justify-center rounded-lg border border-line-3 bg-surface px-3.5 py-2 text-sm font-medium text-ink transition hover:bg-surface-2"
                >
                  Sign in with SSO
                </a>
              </div>
            </>
          )}
          <div className="mt-4 flex items-center justify-between border-t border-line-2 pt-3 text-xs">
            {mode === "workspace" ? (
              <button onClick={() => setMode("signup")} className="text-brand-hover hover:underline">
                Create a workspace
              </button>
            ) : (
              <button onClick={() => setMode("workspace")} className="text-brand-hover hover:underline">
                Sign in to a workspace
              </button>
            )}
            <button
              onClick={() => setMode(mode === "operator" ? "workspace" : "operator")}
              className="text-ink-4 hover:text-ink-2"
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
  const [tab, setTab] = useState<Tab>("Overview");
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
      <header className="sticky top-0 z-10 border-b border-line bg-canvas/80 backdrop-blur">
        <div className="mx-auto flex max-w-6xl items-center justify-between px-6 py-3.5">
          <div className="flex items-center gap-2.5">
            <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-brand text-sm font-bold text-white">
              C
            </span>
            <span className="font-semibold tracking-tight">CDP Console</span>
          </div>
          <div className="flex items-center gap-3">
            <ThemeToggle />
            {isTenantUser && (
              <Badge className="bg-brand-tint text-brand-hover">{me.tenantName}</Badge>
            )}
            <span className="text-xs text-ink-3">{me.email}</span>
            <button
              onClick={() => logout.mutate()}
              className="text-xs text-ink-4 underline-offset-2 hover:text-brand-hover hover:underline"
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
        <div className="min-w-0 space-y-6">
          {showOnboarding && selectedTenant && (
            <OnboardingWizard
              tenantId={selectedTenant.id}
              initialKey={signupKey}
              onDone={() => setOnboardingDone(true)}
            />
          )}
          {selectedTenant ? (
            <>
              <div className="flex gap-1 overflow-x-auto rounded-xl border border-line bg-surface p-1 shadow-sm [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
                {TABS.map((t) => {
                  const Icon = TAB_ICONS[t];
                  return (
                    <button
                      key={t}
                      onClick={() => setTab(t)}
                      className={`flex shrink-0 items-center justify-center gap-1.5 rounded-lg px-3 py-1.5 text-sm font-medium transition duration-150 ${
                        tab === t
                          ? "bg-brand-tint text-brand-hover"
                          : "text-ink-2 hover:bg-surface-2"
                      }`}
                    >
                      <Icon className="h-4 w-4 shrink-0" strokeWidth={1.75} />
                      <span>{t}</span>
                    </button>
                  );
                })}
              </div>
              <FadeIn key={tab}>
              {tab === "Overview" && (
                <OverviewPanel tenantId={selectedTenant.id} onNavigate={(t) => setTab(t as Tab)} />
              )}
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
              {tab === "Journeys" && <JourneysPanel tenantId={selectedTenant.id} />}
              {tab === "Live" && <LivePanel tenantId={selectedTenant.id} />}
              {tab === "Analytics" && <AnalyticsPanel tenantId={selectedTenant.id} />}
              {tab === "Audit" && <AuditPanel tenantId={selectedTenant.id} />}
              {tab === "Settings" && <SettingsPanel tenantId={selectedTenant.id} />}
              </FadeIn>
            </>
          ) : (
            <Card>
              <div className="flex flex-col items-center justify-center gap-1 py-10 text-center">
                <p className="text-sm font-medium text-ink-2">No workspace selected</p>
                <p className="text-sm text-ink-3">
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
      <h2 className="px-1 text-xs font-semibold uppercase tracking-wider text-ink-3">
        Workspaces
      </h2>
      <nav className="space-y-1">
        {loading && <p className="px-1 text-sm text-ink-4">Loading…</p>}
        {tenants.map((t) => {
          const active = selected === t.id;
          return (
            <button
              key={t.id}
              onClick={() => onSelect(t.id)}
              className={`w-full rounded-lg px-3 py-2 text-left outline-none transition ${
                active
                  ? "bg-brand-tint ring-1 ring-brand/40"
                  : "hover:bg-surface-2"
              }`}
            >
              <div className="text-sm font-medium text-ink">{t.name}</div>
              <div className="text-xs text-ink-3">{t.slug}</div>
            </button>
          );
        })}
      </nav>

      <form
        className="space-y-2 border-t border-line pt-3"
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
        {create.error && <p className="text-xs text-danger-fg">{String(create.error)}</p>}
      </form>
    </aside>
  );
}

