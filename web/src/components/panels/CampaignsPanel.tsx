"use client";

import { Megaphone } from "lucide-react";
import { useState } from "react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Badge, Button, Card, EmptyState, Input, SkeletonRows } from "@/components/ui";
import { type Campaign, CampaignStatus, Channel, Trigger } from "@/gen/cdp/campaign/v1/campaign_pb";
import { type Segment } from "@/gen/cdp/segment/v1/segment_pb";
import { useCampaigns, useCampaignStats, useCreateCampaign, useDeleteCampaign, useDeliveries, useSegments, useSetCampaignStatus } from "@/lib/api";

const CHANNEL_LABELS: Record<number, string> = {
  [Channel.WEBHOOK]: "webhook",
  [Channel.EMAIL]: "email",
  [Channel.SMS]: "sms",
  [Channel.PUSH]: "push",
};

export function CampaignsPanel({ tenantId }: { tenantId: string }) {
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
          <EmptyState icon={Megaphone} title="No campaigns yet">
            Create one below — it fires when a user enters or exits a segment.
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
          <p className="text-sm text-ink-3">No deliveries yet.</p>
        )}
        <ul className="space-y-1.5">
          {deliveries.data?.deliveries.map((d) => (
            <li key={d.id} className="flex flex-wrap items-baseline gap-2 rounded-lg border border-line px-3.5 py-2 text-sm">
              <span className="text-xs tabular-nums text-ink-4">
                {d.createdAt ? timestampDate(d.createdAt).toLocaleTimeString() : ""}
              </span>
              <Badge
                className={
                  d.status === "sent"
                    ? "bg-ok-bg text-ok-fg"
                    : d.status === "skipped"
                      ? "bg-surface-2 text-ink-2"
                      : "bg-danger-bg text-danger-fg"
                }
              >
                {d.status}
              </Badge>
              <span className="font-medium text-ink">{d.campaignName}</span>
              <span className="text-xs text-ink-3">
                → {d.userId} via {CHANNEL_LABELS[d.channel]}
              </span>
              {d.detail && (
                <span className="w-full truncate text-xs text-ink-3">{d.detail}</span>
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
  const [showStats, setShowStats] = useState(false);
  const active = campaign.status === CampaignStatus.ACTIVE;
  const isAB = campaign.variants.length > 0;

  return (
    <li className="rounded-lg border border-line p-3.5">
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2.5">
            <span className="font-medium text-ink">{campaign.name}</span>
            <Badge className={active ? "bg-ok-bg text-ok-fg" : "bg-surface-2 text-ink-2"}>
              {active ? "active" : "paused"}
            </Badge>
            {isAB && <Badge className="bg-brand-tint text-brand-hover">A/B</Badge>}
          </div>
          <p className="mt-1 text-xs text-ink-3">
            when a user {campaign.trigger === Trigger.ON_ENTER ? "enters" : "exits"}{" "}
            <span className="font-medium text-ink-2">{segmentName}</span> →{" "}
            {CHANNEL_LABELS[campaign.channel]}
            {campaign.cooldownHours > 0 && `, max once per ${campaign.cooldownHours}h`}
            {isAB &&
              ` · ${campaign.variants.map((v) => `${v.name} ${v.weight}`).join(" / ")}`}
            {campaign.goalEvent && ` · goal: ${campaign.goalEvent}`}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <Button variant="secondary" onClick={() => setShowStats((v) => !v)}>
            {showStats ? "Hide stats" : "Stats"}
          </Button>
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
            className="text-danger-fg"
            disabled={remove.isPending}
            onClick={() => remove.mutate(campaign.id)}
          >
            Delete
          </Button>
        </div>
      </div>
      {isAB ? (
        <div className="mt-2 space-y-1">
          {campaign.variants.map((v) => (
            <p key={v.name} className="rounded bg-surface-2 px-2 py-1 text-xs text-ink-2">
              <span className="font-medium">{v.name}: </span>
              {v.subject && <span className="font-medium">{v.subject} — </span>}
              {v.body}
            </p>
          ))}
        </div>
      ) : (
        <p className="mt-2 rounded bg-surface-2 px-2 py-1 text-xs text-ink-2">
          {campaign.subject && <span className="font-medium">{campaign.subject} — </span>}
          {campaign.body}
        </p>
      )}
      {showStats && <CampaignStats tenantId={tenantId} campaignId={campaign.id} />}
    </li>
  );
}

// CampaignStats shows per-variant outcomes; with a goal event, conversions
// count recipients who performed it after the variant's first send.
function CampaignStats({ tenantId, campaignId }: { tenantId: string; campaignId: string }) {
  const stats = useCampaignStats(tenantId, campaignId);
  if (stats.isLoading) return <SkeletonRows rows={2} />;
  const variants = stats.data?.variants ?? [];
  if (variants.length === 0) {
    return <p className="mt-2 text-xs text-ink-3">No deliveries yet.</p>;
  }
  return (
    <div className="mt-2 overflow-x-auto border-t border-line-2 pt-2">
      <table className="w-full text-xs tabular-nums">
        <thead>
          <tr className="text-left text-ink-4">
            <th className="py-1 pr-4 font-medium">Variant</th>
            <th className="py-1 pr-4 font-medium">Sent</th>
            <th className="py-1 pr-4 font-medium">Failed</th>
            <th className="py-1 pr-4 font-medium">Skipped</th>
            {stats.data?.goalEvent && <th className="py-1 pr-4 font-medium">Conversions</th>}
            {stats.data?.goalEvent && <th className="py-1 font-medium">Rate</th>}
          </tr>
        </thead>
        <tbody>
          {variants.map((v) => (
            <tr key={v.name} className="border-t border-line-2 text-ink-2">
              <td className="py-1 pr-4 font-medium text-ink">{v.name || "—"}</td>
              <td className="py-1 pr-4">{v.sent}</td>
              <td className="py-1 pr-4">{v.failed}</td>
              <td className="py-1 pr-4">{v.skipped}</td>
              {stats.data?.goalEvent && <td className="py-1 pr-4">{v.conversions}</td>}
              {stats.data?.goalEvent && (
                <td className="py-1">
                  {v.sent > 0 ? `${((v.conversions / v.sent) * 100).toFixed(1)}%` : "—"}
                </td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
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
  const [ab, setAb] = useState(false);
  const [variants, setVariants] = useState<VariantDraft[]>(defaultVariants);
  const [goalEvent, setGoalEvent] = useState("");

  const variantsValid = !ab || variants.every((v) => v.body.trim() !== "");

  const submit = () =>
    create.mutate(
      {
        name: name.trim(),
        segmentId,
        trigger,
        channel,
        configJson: channel === Channel.WEBHOOK ? JSON.stringify({ url: webhookUrl.trim() }) : "{}",
        subject: ab ? "" : subject.trim(),
        body: ab ? "" : body.trim(),
        cooldownHours: cooldown,
        variants: ab
          ? variants.map((v) => ({ ...v, subject: v.subject.trim(), body: v.body.trim() }))
          : [],
        goalEvent: goalEvent.trim(),
      },
      {
        onSuccess: () => {
          setName(""); setSubject(""); setBody(""); setWebhookUrl("");
          setAb(false); setVariants(defaultVariants()); setGoalEvent("");
        },
      },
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
          <label className="flex items-center gap-1.5 text-xs text-ink-2">
            when a user
            <select
              value={trigger}
              onChange={(e) => setTrigger(Number(e.target.value))}
              className="rounded-lg border border-line-3 bg-surface px-2 py-2 text-sm outline-none"
            >
              <option value={Trigger.ON_ENTER}>enters</option>
              <option value={Trigger.ON_EXIT}>exits</option>
            </select>
            <select
              value={segmentId}
              onChange={(e) => setSegmentId(e.target.value)}
              className="rounded-lg border border-line-3 bg-surface px-2 py-2 text-sm outline-none"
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
              className="rounded-lg border border-line-3 bg-surface px-2 py-2 text-sm outline-none"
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
        <label className="flex items-center gap-1.5 text-xs text-ink-2">
          <input
            type="checkbox"
            checked={ab}
            onChange={(e) => setAb(e.target.checked)}
            className="accent-brand"
          />
          A/B test — split users between message variants
        </label>
        {ab ? (
          <div className="space-y-2">
            {variants.map((v, i) => (
              <VariantEditor
                key={i}
                variant={v}
                onChange={(x) => setVariants(variants.map((y, j) => (j === i ? x : y)))}
                onRemove={
                  variants.length > 2
                    ? () => setVariants(variants.filter((_, j) => j !== i))
                    : undefined
                }
              />
            ))}
            <div className="flex flex-wrap items-center gap-3">
              {variants.length < 5 && (
                <button
                  onClick={() =>
                    setVariants([
                      ...variants,
                      { name: String.fromCharCode(65 + variants.length), subject: "", body: "", weight: 50 },
                    ])
                  }
                  className="text-xs text-brand-hover hover:underline"
                >
                  + variant
                </button>
              )}
              <label className="flex items-center gap-1.5 text-xs text-ink-2">
                goal event (conversion)
                <Input
                  className="max-w-44"
                  placeholder="e.g. purchase"
                  value={goalEvent}
                  onChange={(e) => setGoalEvent(e.target.value)}
                />
              </label>
            </div>
          </div>
        ) : (
          <>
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
              className="w-full rounded-lg border border-line-3 bg-surface px-3 py-2 text-sm text-ink outline-none transition placeholder:text-ink-4 focus:border-brand focus:ring-2 focus:ring-brand/20"
            />
          </>
        )}
        <div className="flex flex-wrap items-center gap-2 border-t border-line-2 pt-3">
          <label className="flex items-center gap-1.5 text-xs text-ink-2">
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
              (ab ? !variantsValid : !body.trim()) ||
              (channel === Channel.WEBHOOK && !webhookUrl.trim())
            }
          >
            {create.isPending ? "Creating…" : "Create campaign"}
          </Button>
        </div>
        {create.error && <p className="text-xs text-danger-fg">{String(create.error)}</p>}
      </div>
    </Card>
  );
}

type VariantDraft = { name: string; subject: string; body: string; weight: number };

const defaultVariants = (): VariantDraft[] => [
  { name: "A", subject: "", body: "", weight: 50 },
  { name: "B", subject: "", body: "", weight: 50 },
];

function VariantEditor({
  variant,
  onChange,
  onRemove,
}: {
  variant: VariantDraft;
  onChange: (v: VariantDraft) => void;
  onRemove?: () => void;
}) {
  return (
    <div className="rounded-lg border border-line-2 bg-surface-2/50 p-3">
      <div className="mb-2 flex flex-wrap items-center gap-2">
        <Input
          className="max-w-20"
          placeholder="Name"
          value={variant.name}
          onChange={(e) => onChange({ ...variant, name: e.target.value })}
        />
        <label className="flex items-center gap-1.5 text-xs text-ink-2">
          weight
          <Input
            className="max-w-20"
            type="number"
            min={1}
            value={variant.weight}
            onChange={(e) => onChange({ ...variant, weight: Number(e.target.value) || 1 })}
          />
        </label>
        <Input
          className="max-w-72"
          placeholder="Subject (optional)"
          value={variant.subject}
          onChange={(e) => onChange({ ...variant, subject: e.target.value })}
        />
        {onRemove && (
          <button onClick={onRemove} className="ml-auto text-xs text-ink-4 hover:text-danger-fg">
            Remove
          </button>
        )}
      </div>
      <textarea
        placeholder="Variant message body"
        value={variant.body}
        onChange={(e) => onChange({ ...variant, body: e.target.value })}
        rows={2}
        className="w-full rounded-lg border border-line-3 bg-surface px-3 py-2 text-sm text-ink outline-none transition placeholder:text-ink-4 focus:border-brand focus:ring-2 focus:ring-brand/20"
      />
    </div>
  );
}

