"use client";

import { useState } from "react";

import { Badge, Button, Card, Input } from "@/components/ui";
import { useCreateProvider, useDeleteProvider, useProviders, useTestProvider } from "@/lib/api";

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

export function SettingsPanel({ tenantId }: { tenantId: string }) {
  const providers = useProviders(tenantId);
  const remove = useDeleteProvider(tenantId);

  return (
    <div className="space-y-6">
      <Card title="Messaging providers">
        <p className="mb-4 text-xs text-stone-500">
          Campaigns deliver through your own providers. Credentials are encrypted at rest and
          never shown again after saving. The default provider per channel is used unless a
          campaign overrides it.
        </p>
        {providers.isLoading && <p className="text-sm text-stone-400">Loading…</p>}
        {providers.data?.providers.length === 0 && (
          <p className="rounded-lg border border-dashed border-stone-200 p-4 text-center text-sm text-stone-500">
            No providers yet — without one, email/SMS/Telegram campaigns only log their messages.
          </p>
        )}
        <ul className="space-y-2.5">
          {providers.data?.providers.map((p) => (
            <li key={p.id} className="rounded-lg border border-stone-200 p-3.5">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-2.5">
                  <span className="font-medium text-stone-800">{p.name}</span>
                  <Badge className="bg-[#f3e6df] text-[#b5563a]">{p.channel}</Badge>
                  <Badge className="bg-stone-100 text-stone-600">
                    {KINDS[p.kind]?.label ?? p.kind}
                  </Badge>
                  {p.isDefault && <Badge className="bg-green-50 text-green-700">default</Badge>}
                </div>
                <div className="flex items-center gap-2">
                  <TestButton tenantId={tenantId} providerId={p.id} channel={p.channel} />
                  <Button
                    variant="secondary"
                    className="text-red-600"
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
    </div>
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
          <Badge className="bg-green-50 text-green-700">delivered</Badge>
        ) : (
          <span className="max-w-56 truncate text-xs text-red-600" title={test.data.detail}>
            {test.data.detail}
          </span>
        ))}
      {test.error && <span className="text-xs text-red-600">{String(test.error)}</span>}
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
            className="rounded-lg border border-stone-300 bg-white px-2 py-2 text-sm outline-none"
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
          <label className="flex items-center gap-1.5 text-xs text-stone-600">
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
        <div className="flex items-center justify-end border-t border-stone-100 pt-3">
          <Button onClick={submit} disabled={create.isPending || !name.trim()}>
            {create.isPending ? "Saving…" : "Save provider"}
          </Button>
        </div>
        {create.error && <p className="text-xs text-red-600">{String(create.error)}</p>}
      </div>
    </Card>
  );
}
