"use client";

import { useState } from "react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Badge, Button, Card, EmptyState, Input, SkeletonRows } from "@/components/ui";
import { type Campaign, CampaignStatus, Channel, Trigger } from "@/gen/cdp/campaign/v1/campaign_pb";
import { type Segment } from "@/gen/cdp/segment/v1/segment_pb";
import { useCampaigns, useCreateCampaign, useDeleteCampaign, useDeliveries, useSegments, useSetCampaignStatus } from "@/lib/api";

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
  const active = campaign.status === CampaignStatus.ACTIVE;

  return (
    <li className="rounded-lg border border-line p-3.5">
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2.5">
            <span className="font-medium text-ink">{campaign.name}</span>
            <Badge className={active ? "bg-ok-bg text-ok-fg" : "bg-surface-2 text-ink-2"}>
              {active ? "active" : "paused"}
            </Badge>
          </div>
          <p className="mt-1 text-xs text-ink-3">
            when a user {campaign.trigger === Trigger.ON_ENTER ? "enters" : "exits"}{" "}
            <span className="font-medium text-ink-2">{segmentName}</span> →{" "}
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
            className="text-danger-fg"
            disabled={remove.isPending}
            onClick={() => remove.mutate(campaign.id)}
          >
            Delete
          </Button>
        </div>
      </div>
      <p className="mt-2 rounded bg-surface-2 px-2 py-1 text-xs text-ink-2">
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
              !body.trim() ||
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

