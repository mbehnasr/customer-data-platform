"use client";

import { Plug } from "lucide-react";
import { useEffect, useState } from "react";

import { timestampDate } from "@bufbuild/protobuf/wkt";

import { ColumnChart, QuotaBar } from "@/components/charts";
import { Badge, Button, Card, EmptyState, Input, SkeletonRows, Spinner, useToast } from "@/components/ui";
import {
  useCreateCheckout,
  useCreateMcpToken,
  useCreateProvider,
  useDeleteMcpToken,
  useDeleteProvider,
  useMcpTokens,
  usePayments,
  usePlans,
  useProviders,
  useSetTenantPlan,
  useTestProvider,
  useUsage,
} from "@/lib/api";
import { useMe } from "@/lib/auth";

// Per-kind credential fields; values become the write-only config_json.
const KINDS: Record<
  string,
  { channel: string; label: string; fields: { key: string; label: string; secret?: boolean }[] }
> = {
  smtp: {
    channel: "email",
    label: "SMTP",
    fields: [
      { key: "host", label: "Host" },
      { key: "port", label: "Port (default 587)" },
      { key: "username", label: "Username" },
      { key: "password", label: "Password", secret: true },
      { key: "from", label: "From address" },
    ],
  },
  sendgrid: {
    channel: "email",
    label: "SendGrid",
    fields: [
      { key: "api_key", label: "API key", secret: true },
      { key: "from", label: "From address" },
    ],
  },
  twilio: {
    channel: "sms",
    label: "Twilio",
    fields: [
      { key: "account_sid", label: "Account SID" },
      { key: "auth_token", label: "Auth token", secret: true },
      { key: "from", label: "From number" },
    ],
  },
  kavenegar: {
    channel: "sms",
    label: "Kavenegar",
    fields: [
      { key: "api_key", label: "API key", secret: true },
      { key: "sender", label: "Sender line (optional)" },
    ],
  },
  telegram_bot: {
    channel: "telegram",
    label: "Telegram bot",
    fields: [{ key: "bot_token", label: "Bot token", secret: true }],
  },
  generic_webhook: {
    channel: "webhook",
    label: "Webhook",
    fields: [{ key: "url", label: "URL" }],
  },
};

const RECIPIENT_HINT: Record<string, string> = {
  email: "test recipient email",
  sms: "test recipient phone",
  telegram: "test chat id",
  webhook: "(recipient not needed)",
};

// formatMoney renders a charge amount in its currency's minor units.
function formatMoney(minor: number, currency: string): string {
  if (currency.toLowerCase() === "usd") return `$${(minor / 100).toLocaleString()}`;
  return `${minor.toLocaleString()} ${currency.toUpperCase()}`;
}

// PlanUsageCard shows the workspace's plan and measured event volume; the quota
// is enforced at the ingestion gateway. Operators can switch plans directly; a
// workspace owner can buy a paid plan through the payment gateway.
function PlanUsageCard({ tenantId }: { tenantId: string }) {
  const me = useMe();
  const isOperator = me.data?.kind === "operator";
  const isOwner = me.data?.kind === "tenant_user" && me.data?.role === "owner";
  const usage = useUsage(tenantId);
  const plans = usePlans(isOperator || isOwner);
  const setPlan = useSetTenantPlan(tenantId);
  const checkout = useCreateCheckout(tenantId);
  const payments = usePayments(isOwner ? tenantId : undefined);
  const { push } = useToast();

  // Surface the payment gateway's return (?payment=ok|failed), then clean the URL.
  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const status = params.get("payment");
    if (!status) return;
    push(status === "ok" ? "Payment received — your plan is active" : "Payment was not completed", status === "ok" ? "success" : "error");
    usage.refetch();
    params.delete("payment");
    const qs = params.toString();
    window.history.replaceState({}, "", window.location.pathname + (qs ? `?${qs}` : ""));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const plan = usage.data?.plan;
  const used = Number(usage.data?.eventsThisMonth ?? 0n);
  const limit = Number(plan?.monthlyEventLimit ?? 0n);
  const pct = limit > 0 ? Math.min(100, (used / limit) * 100) : 0;
  const history = usage.data?.history ?? [];
  const expiresAt = usage.data?.planExpiresAt;
  const upgradeable = (plans.data?.plans ?? []).filter(
    (p) => Number(p.priceMinor) > 0 && p.id !== plan?.id,
  );

  const startCheckout = (planId: string) =>
    checkout.mutate(
      { planId },
      {
        onSuccess: (res) => {
          window.location.href = res.redirectUrl;
        },
        onError: (err) => push(String(err), "error"),
      },
    );

  return (
    <Card title="Plan & usage">
      {usage.isLoading && <SkeletonRows rows={2} />}
      {plan && (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-2.5">
            <Badge className="bg-brand-tint text-brand-hover">{plan.name}</Badge>
            <span className="text-xs text-ink-3">
              {limit > 0 ? `${limit.toLocaleString()} events/month` : "unlimited events"}
              {Number(plan.priceUsdCents) > 0 &&
                ` · $${(Number(plan.priceUsdCents) / 100).toLocaleString()}/mo`}
            </span>
            {isOperator && (
              <select
                value={plan.id}
                onChange={(e) =>
                  setPlan.mutate(e.target.value, {
                    onSuccess: () => push("Plan updated"),
                    onError: (err) => push(String(err), "error"),
                  })
                }
                className="ml-auto rounded-lg border border-line-3 bg-surface px-2 py-1.5 text-xs outline-none"
              >
                {plans.data?.plans.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            )}
          </div>
          {expiresAt && (
            <p className="text-xs text-ink-3">
              Renews on{" "}
              <span className="font-medium text-ink-2">
                {new Date(expiresAt).toLocaleDateString()}
              </span>
            </p>
          )}
          <div>
            <div className="mb-1 flex items-baseline justify-between text-xs">
              <span className="text-ink-2">
                <span className="font-medium tabular-nums text-ink">{used.toLocaleString()}</span>{" "}
                events this month
              </span>
              {limit > 0 && <span className="tabular-nums text-ink-4">{pct.toFixed(0)}% of quota</span>}
            </div>
            {limit > 0 && <QuotaBar used={used} limit={limit} />}
          </div>
          {history.length > 1 && (
            <div>
              <p className="mb-1.5 text-xs text-ink-4">Monthly volume</p>
              <ColumnChart
                data={history.map((m) => ({
                  label: m.month.slice(2),
                  value: Number(m.events),
                  title: `${Number(m.events).toLocaleString()} events in ${m.month}`,
                }))}
                height={110}
              />
            </div>
          )}
          {isOwner && upgradeable.length > 0 && (
            <div className="border-t border-line-2 pt-3">
              <p className="mb-2 text-xs font-medium text-ink-2">Upgrade your plan</p>
              <div className="flex flex-wrap gap-2">
                {upgradeable.map((p) => (
                  <Button
                    key={p.id}
                    variant="secondary"
                    disabled={checkout.isPending}
                    onClick={() => startCheckout(p.id)}
                  >
                    {p.name} · {formatMoney(Number(p.priceMinor), p.currency)}
                  </Button>
                ))}
              </div>
              <p className="mt-2 text-xs text-ink-4">
                You&apos;ll be sent to our payment provider; your plan activates once payment
                completes.
              </p>
            </div>
          )}
          {isOwner && (payments.data?.orders.length ?? 0) > 0 && (
            <div className="border-t border-line-2 pt-3">
              <p className="mb-1.5 text-xs text-ink-4">Payment history</p>
              <ul className="space-y-1">
                {payments.data!.orders.slice(0, 5).map((o) => (
                  <li key={o.id} className="flex items-center justify-between gap-2 text-xs">
                    <span className="text-ink-2">
                      {o.planId} · {formatMoney(Number(o.amountMinor), o.currency)}
                    </span>
                    <span className={o.status === "paid" ? "text-emerald-600" : "text-ink-4"}>
                      {o.status}
                      {o.createdAt ? ` · ${new Date(o.createdAt).toLocaleDateString()}` : ""}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          )}
          <p className="text-xs text-ink-4">
            Volume is measured from the analytics store; the gateway rejects events beyond the
            plan quota.
          </p>
        </div>
      )}
    </Card>
  );
}

export function SettingsPanel({ tenantId }: { tenantId: string }) {
  const providers = useProviders(tenantId);
  const remove = useDeleteProvider(tenantId);

  return (
    <div className="space-y-6">
      <PlanUsageCard tenantId={tenantId} />
      <Card title="Messaging providers">
        <p className="mb-4 text-xs text-ink-3">
          Campaigns deliver through your own providers. Credentials are encrypted at rest and
          never shown again after saving. The default provider per channel is used unless a
          campaign overrides it.
        </p>
        {providers.isLoading && <p className="text-sm text-ink-4">Loading…</p>}
        {providers.data?.providers.length === 0 && (
          <p className="rounded-lg border border-dashed border-line p-4 text-center text-sm text-ink-3">
            No providers yet — without one, email/SMS/Telegram campaigns only log their messages.
          </p>
        )}
        <ul className="space-y-2.5">
          {providers.data?.providers.map((p) => (
            <li key={p.id} className="rounded-lg border border-line p-3.5">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-2.5">
                  <span className="font-medium text-ink">{p.name}</span>
                  <Badge className="bg-brand-tint text-brand-hover">{p.channel}</Badge>
                  <Badge className="bg-surface-2 text-ink-2">
                    {KINDS[p.kind]?.label ?? p.kind}
                  </Badge>
                  {p.isDefault && <Badge className="bg-ok-bg text-ok-fg">default</Badge>}
                </div>
                <div className="flex items-center gap-2">
                  <TestButton tenantId={tenantId} providerId={p.id} channel={p.channel} />
                  <Button
                    variant="secondary"
                    className="text-danger-fg"
                    disabled={remove.isPending}
                    onClick={() => remove.mutate(p.id)}
                  >
                    Delete
                  </Button>
                </div>
              </div>
            </li>
          ))}
        </ul>
      </Card>
      <ProviderBuilder tenantId={tenantId} />
      <McpTokensCard tenantId={tenantId} />
    </div>
  );
}

// McpTokensCard mints and revokes workspace-scoped tokens for connecting an AI
// assistant (Claude) via MCP. The token value is shown exactly once.
function McpTokensCard({ tenantId }: { tenantId: string }) {
  const tokens = useMcpTokens(tenantId);
  const create = useCreateMcpToken(tenantId);
  const remove = useDeleteMcpToken(tenantId);
  const toast = useToast();
  const [name, setName] = useState("");
  const [minted, setMinted] = useState<string | null>(null);

  const licenseGated = String(create.error ?? "").includes("not licensed");

  return (
    <Card title="AI assistant access (MCP)">
      <p className="mb-4 text-xs text-ink-3">
        Tokens let your team connect Claude to this workspace via the Model Context Protocol —
        create segments, launch campaigns, and query analytics by asking. Each token is scoped to
        this workspace only. See docs/customer/MCP.md for setup.
      </p>
      {tokens.isLoading && <SkeletonRows rows={2} />}
      {tokens.data?.tokens.length === 0 && (
        <EmptyState icon={Plug} title="Nothing configured yet">No tokens yet — mint one below to connect an assistant.</EmptyState>
      )}
      <ul className="space-y-2.5">
        {tokens.data?.tokens.map((t) => (
          <li key={t.id} className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-line p-3.5">
            <div className="flex items-center gap-2.5">
              <span className="font-medium text-ink">{t.name}</span>
              <span className="text-xs text-ink-4">
                created {t.createdAt ? timestampDate(t.createdAt).toLocaleDateString() : "—"}
                {" · "}
                {t.lastUsedAt
                  ? `last used ${timestampDate(t.lastUsedAt).toLocaleString()}`
                  : "never used"}
              </span>
            </div>
            <Button
              variant="secondary"
              className="text-danger-fg"
              disabled={remove.isPending}
              onClick={() =>
                remove.mutate(t.id, { onSuccess: () => toast.push("Token revoked") })
              }
            >
              Revoke
            </Button>
          </li>
        ))}
      </ul>

      {minted && (
        <div className="mt-4 rounded-lg border border-warn-line bg-warn-bg p-3">
          <p className="text-xs font-medium text-warn-fg">
            Copy this token now — it is shown only once.
          </p>
          <code className="mt-1.5 block break-all rounded bg-surface px-2 py-1.5 font-mono text-xs text-ink">
            {minted}
          </code>
        </div>
      )}

      <form
        className="mt-4 flex flex-wrap gap-2 border-t border-line-2 pt-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (!name.trim()) return;
          create.mutate(name.trim(), {
            onSuccess: (r) => {
              setMinted(r.token);
              setName("");
              toast.push("MCP token minted");
            },
            onError: (err) => toast.push(String(err), "error"),
          });
        }}
      >
        <Input
          className="flex-1"
          placeholder="Token name, e.g. marketing-claude"
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <Button type="submit" variant="secondary" disabled={create.isPending || !name.trim()}>
          {create.isPending ? <Spinner /> : "Mint token"}
        </Button>
      </form>
      {licenseGated && (
        <p className="mt-2 text-xs text-ink-3">
          MCP is a licensed feature — contact your operator to enable it.
        </p>
      )}
    </Card>
  );
}

function TestButton({
  tenantId,
  providerId,
  channel,
}: {
  tenantId: string;
  providerId: string;
  channel: string;
}) {
  const test = useTestProvider(tenantId);
  const [to, setTo] = useState("");
  const needsRecipient = channel !== "webhook";

  return (
    <span className="flex items-center gap-2">
      {needsRecipient && (
        <Input
          className="max-w-48"
          placeholder={RECIPIENT_HINT[channel]}
          value={to}
          onChange={(e) => setTo(e.target.value)}
        />
      )}
      <Button
        variant="secondary"
        disabled={test.isPending || (needsRecipient && !to.trim())}
        onClick={() => test.mutate({ providerId, to: to.trim() })}
      >
        {test.isPending ? "Sending…" : "Send test"}
      </Button>
      {test.data &&
        (test.data.ok ? (
          <Badge className="bg-ok-bg text-ok-fg">delivered</Badge>
        ) : (
          <span className="max-w-56 truncate text-xs text-danger-fg" title={test.data.detail}>
            {test.data.detail}
          </span>
        ))}
      {test.error && <span className="text-xs text-danger-fg">{String(test.error)}</span>}
    </span>
  );
}

function ProviderBuilder({ tenantId }: { tenantId: string }) {
  const create = useCreateProvider(tenantId);
  const [kind, setKind] = useState("smtp");
  const [name, setName] = useState("");
  const [isDefault, setIsDefault] = useState(true);
  const [fields, setFields] = useState<Record<string, string>>({});
  const spec = KINDS[kind];

  const submit = () => {
    const config: Record<string, string | number> = {};
    for (const f of spec.fields) {
      const v = (fields[f.key] ?? "").trim();
      if (v === "") continue;
      config[f.key] = f.key === "port" ? Number(v) || 587 : v;
    }
    create.mutate(
      {
        channel: spec.channel,
        kind,
        name: name.trim(),
        configJson: JSON.stringify(config),
        isDefault,
      },
      { onSuccess: () => { setName(""); setFields({}); } },
    );
  };

  return (
    <Card title="Add provider">
      <div className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <select
            value={kind}
            onChange={(e) => { setKind(e.target.value); setFields({}); }}
            className="rounded-lg border border-line-3 bg-surface px-2 py-2 text-sm outline-none"
          >
            {Object.entries(KINDS).map(([k, s]) => (
              <option key={k} value={k}>
                {s.label} ({s.channel})
              </option>
            ))}
          </select>
          <Input
            className="max-w-56"
            placeholder="Name, e.g. Production SMTP"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <label className="flex items-center gap-1.5 text-xs text-ink-2">
            <input
              type="checkbox"
              checked={isDefault}
              onChange={(e) => setIsDefault(e.target.checked)}
            />
            default for {spec.channel}
          </label>
        </div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          {spec.fields.map((f) => (
            <Input
              key={f.key}
              type={f.secret ? "password" : "text"}
              placeholder={f.label}
              autoComplete="off"
              value={fields[f.key] ?? ""}
              onChange={(e) => setFields({ ...fields, [f.key]: e.target.value })}
            />
          ))}
        </div>
        <div className="flex items-center justify-end border-t border-line-2 pt-3">
          <Button onClick={submit} disabled={create.isPending || !name.trim()}>
            {create.isPending ? "Saving…" : "Save provider"}
          </Button>
        </div>
        {create.error && <p className="text-xs text-danger-fg">{String(create.error)}</p>}
      </div>
    </Card>
  );
}
