"use client";

// Standalone customer profile page, opened in a new tab from the Profiles
// list. It answers "who is this person and what have they done?" by joining
// the three stores that each hold part of the answer: traits from Postgres,
// the event timeline from ClickHouse, and messages sent from the delivery log.
import { type Timestamp, timestampDate } from "@bufbuild/protobuf/wkt";
import {
  Activity,
  ArrowLeft,
  Clock,
  Mail,
  MessageSquare,
  Send,
  Smartphone,
  Sparkles,
  User,
  UserCheck,
  Webhook,
} from "lucide-react";
import { use, useMemo } from "react";

import { CountUp, FadeIn, Stagger, StaggerItem } from "@/components/motion";
import { Badge, Card, EmptyState, Skeleton, StatTile } from "@/components/ui";
import { Channel } from "@/gen/cdp/campaign/v1/campaign_pb";
import { useProfile, useUserDeliveries, useUserEvents } from "@/lib/api";

const CHANNEL_META: Record<number, { label: string; icon: typeof Mail }> = {
  [Channel.EMAIL]: { label: "email", icon: Mail },
  [Channel.SMS]: { label: "sms", icon: MessageSquare },
  [Channel.PUSH]: { label: "push", icon: Smartphone },
  [Channel.TELEGRAM]: { label: "telegram", icon: Send },
  [Channel.WEBHOOK]: { label: "webhook", icon: Webhook },
};

export default function UserPage({
  params,
}: {
  params: Promise<{ tenantId: string; userId: string }>;
}) {
  const { tenantId, userId: rawUserId } = use(params);
  const userId = decodeURIComponent(rawUserId);

  const profile = useProfile(tenantId, userId);
  const events = useUserEvents(tenantId, userId);
  const deliveries = useUserDeliveries(tenantId, userId);

  const traits: Record<string, unknown> = useMemo(() => {
    try {
      return JSON.parse(profile.data?.profile?.traitsJson || "{}");
    } catch {
      return {};
    }
  }, [profile.data]);

  const evs = events.data?.events ?? [];
  const msgs = deliveries.data?.deliveries ?? [];
  const p = profile.data?.profile;

  return (
    <main className="mx-auto max-w-5xl px-6 py-8">
      <a
        href="/"
        className="mb-5 inline-flex items-center gap-1.5 text-xs text-ink-3 transition hover:text-brand-hover"
      >
        <ArrowLeft className="h-3.5 w-3.5" strokeWidth={2} />
        Back to console
      </a>

      <FadeIn>
        <div className="flex flex-wrap items-center gap-3">
          <span className="flex h-11 w-11 items-center justify-center rounded-xl bg-brand-tint text-brand-hover">
            <User className="h-5 w-5" strokeWidth={1.75} />
          </span>
          <div className="min-w-0">
            <h1 className="truncate font-mono text-lg font-semibold tracking-tight text-ink">
              {userId}
            </h1>
            <p className="text-xs text-ink-3">
              {typeof traits.email === "string" ? traits.email : "customer profile"}
            </p>
          </div>
        </div>
      </FadeIn>

      {/* A plain-language read of the numbers below, so the page opens with an
          answer rather than four cards to interpret. Computed from the same
          data on screen — no model involved, so it cannot drift or invent. */}
      <FadeIn delay={0.05} className="mt-5">
        <ActivityBrief traits={traits} events={evs} messages={msgs} lastSeen={p?.lastSeen} />
      </FadeIn>

      <Stagger className="mt-5 grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StaggerItem>
          <StatTile label="Events" icon={Activity} hint="last 100 shown">
            {events.isLoading ? <Skeleton className="h-7 w-14" /> : <CountUp value={evs.length} />}
          </StatTile>
        </StaggerItem>
        <StaggerItem>
          <StatTile label="Messages" icon={Send} hint="all channels">
            {deliveries.isLoading ? (
              <Skeleton className="h-7 w-14" />
            ) : (
              <CountUp value={msgs.length} />
            )}
          </StatTile>
        </StaggerItem>
        <StaggerItem>
          <StatTile label="Traits" icon={User} hint="identify + computed">
            {profile.isLoading ? (
              <Skeleton className="h-7 w-14" />
            ) : (
              <CountUp value={Object.keys(traits).length} />
            )}
          </StatTile>
        </StaggerItem>
        <StaggerItem>
          <StatTile label="Last seen" icon={Clock}>
            <span className="text-base">
              {p?.lastSeen ? relativeTime(timestampDate(p.lastSeen)) : "—"}
            </span>
          </StatTile>
        </StaggerItem>
      </Stagger>

      <div className="mt-6 grid gap-6 lg:grid-cols-[1.3fr_1fr]">
        <FadeIn delay={0.1}>
          <Card title="Activity">
            {events.isLoading && <Skeleton className="h-40 w-full" />}
            {!events.isLoading && evs.length === 0 && (
              <EmptyState icon={Activity} title="No events recorded">
                This profile exists but has no events in the store yet.
              </EmptyState>
            )}
            <ol className="space-y-0">
              {evs.map((e, i) => {
                // Two kinds of row share this timeline. A track event is
                // something the person *did* and always has a name. An
                // identify carries no name at all — it is a profile update,
                // and its properties are the traits that were set. Rendering
                // the raw (empty) name left a blank row, so identify gets its
                // own label, dot and property wording.
                const isIdentify = !e.name && e.type === "identify";
                const traitCount = countProps(e.propertiesJson);
                return (
                  <li key={e.eventId || i} className="relative flex gap-3 pb-4 last:pb-0">
                    <div className="flex flex-col items-center">
                      <span
                        className={`mt-1.5 h-2 w-2 shrink-0 rounded-full ${
                          isIdentify ? "bg-ink-4" : "bg-brand"
                        }`}
                      />
                      {i < evs.length - 1 && <span className="w-px flex-1 bg-line-2" />}
                    </div>
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-baseline gap-2">
                        {isIdentify ? (
                          <span className="inline-flex items-baseline gap-1.5 text-xs font-medium text-ink">
                            <UserCheck
                              className="h-3.5 w-3.5 shrink-0 translate-y-0.5 text-ink-3"
                              strokeWidth={2}
                            />
                            Identified
                          </span>
                        ) : (
                          <span className="font-mono text-xs font-medium text-ink">
                            {e.name || e.type || "event"}
                          </span>
                        )}
                        {isIdentify && traitCount > 0 && (
                          <span className="text-[11px] text-ink-3">
                            set {traitCount} trait{traitCount === 1 ? "" : "s"}
                          </span>
                        )}
                        {!isIdentify && e.type && e.type !== "track" && (
                          <Badge className="bg-surface-2 text-ink-2">{e.type}</Badge>
                        )}
                        <span className="text-[11px] tabular-nums text-ink-4">
                          {e.receivedAt ? timestampDate(e.receivedAt).toLocaleString() : ""}
                        </span>
                      </div>
                      <PropertyList json={e.propertiesJson} />
                    </div>
                  </li>
                );
              })}
            </ol>
          </Card>
        </FadeIn>

        <div className="space-y-6">
          <FadeIn delay={0.15}>
            <Card title="Messages sent">
              {deliveries.isLoading && <Skeleton className="h-24 w-full" />}
              {!deliveries.isLoading && msgs.length === 0 && (
                <EmptyState icon={Send} title="Nothing sent">
                  No campaign or journey has messaged this person yet.
                </EmptyState>
              )}
              <ul className="space-y-2">
                {msgs.map((d) => {
                  const meta = CHANNEL_META[d.channel] ?? { label: "message", icon: Send };
                  const Icon = meta.icon;
                  return (
                    <li key={d.id} className="rounded-lg border border-line p-2.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <Icon className="h-3.5 w-3.5 text-ink-3" strokeWidth={2} />
                        <span className="text-xs font-medium text-ink">{meta.label}</span>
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
                        {d.variant && (
                          <Badge className="bg-brand-tint text-brand-hover">{d.variant}</Badge>
                        )}
                        <span className="ml-auto text-[11px] tabular-nums text-ink-4">
                          {d.createdAt ? timestampDate(d.createdAt).toLocaleString() : ""}
                        </span>
                      </div>
                      <p className="mt-1 truncate text-xs text-ink-2">{d.campaignName}</p>
                      {d.detail && (
                        <p className="mt-0.5 line-clamp-2 text-[11px] text-ink-4">{d.detail}</p>
                      )}
                    </li>
                  );
                })}
              </ul>
            </Card>
          </FadeIn>

          <FadeIn delay={0.2}>
            <Card title="Traits">
              {profile.isLoading && <Skeleton className="h-24 w-full" />}
              {!profile.isLoading && Object.keys(traits).length === 0 && (
                <EmptyState icon={User} title="No traits">
                  Call identify() with traits, or define a computed trait.
                </EmptyState>
              )}
              <dl className="space-y-1">
                {Object.entries(traits).map(([k, v]) => (
                  <div
                    key={k}
                    className="flex items-baseline justify-between gap-3 rounded border border-line-2 px-2.5 py-1.5"
                  >
                    <dt className="truncate font-mono text-xs text-ink-3">{k}</dt>
                    <dd className="truncate font-mono text-xs text-ink">{formatTrait(v)}</dd>
                  </div>
                ))}
              </dl>
            </Card>
          </FadeIn>
        </div>
      </div>
    </main>
  );
}

/**
 * A deterministic summary of this person, derived from the data already on the
 * page. Deliberately rule-based rather than model-generated: it is always
 * consistent with what is shown and costs nothing to render. Wiring the MCP
 * server to an LLM for a written narrative is a natural follow-up.
 */
function ActivityBrief({
  traits,
  events,
  messages,
  lastSeen,
}: {
  traits: Record<string, unknown>;
  events: { name: string }[];
  messages: { status: string }[];
  lastSeen?: Timestamp;
}) {
  const topEvent = useMemo(() => {
    // identify events carry no name; counting them would render an empty
    // "most often ___" in the sentence below.
    const counts = new Map<string, number>();
    for (const e of events) {
      if (!e.name) continue;
      counts.set(e.name, (counts.get(e.name) ?? 0) + 1);
    }
    return [...counts.entries()].sort((a, b) => b[1] - a[1])[0];
  }, [events]);

  if (events.length === 0 && messages.length === 0) return null;

  const days = lastSeen
    ? Math.floor((Date.now() - timestampDate(lastSeen).getTime()) / 86_400_000)
    : null;
  const engagement =
    days === null ? "unknown" : days <= 1 ? "active" : days <= 7 ? "recent" : "dormant";
  const sent = messages.filter((m) => m.status === "sent").length;

  return (
    <div className="rounded-xl border border-line bg-surface-2/50 p-4">
      <div className="flex items-center gap-1.5 text-brand-hover">
        <Sparkles className="h-3.5 w-3.5" strokeWidth={2} />
        <span className="text-[11px] font-semibold uppercase tracking-wider">Brief</span>
      </div>
      <p className="mt-1.5 text-sm text-ink-2">
        <span className="font-medium text-ink">
          {engagement === "active"
            ? "Active customer"
            : engagement === "recent"
              ? "Recently active"
              : engagement === "dormant"
                ? "Dormant customer"
                : "Customer"}
        </span>
        {" — "}
        {events.length > 0 && (
          <>
            <span className="font-medium tabular-nums text-ink">{events.length}</span> recent event
            {events.length === 1 ? "" : "s"}
            {topEvent && (
              <>
                , most often <span className="font-mono text-xs text-ink">{topEvent[0]}</span>
              </>
            )}
          </>
        )}
        {events.length > 0 && messages.length > 0 && "; "}
        {messages.length > 0 && (
          <>
            <span className="font-medium tabular-nums text-ink">{sent}</span> message
            {sent === 1 ? "" : "s"} delivered
          </>
        )}
        {days !== null && (
          <>
            . Last seen{" "}
            <span className="font-medium text-ink">
              {days === 0 ? "today" : days === 1 ? "yesterday" : `${days} days ago`}
            </span>
          </>
        )}
        {typeof traits.plan === "string" && (
          <>
            {" "}
            on the <span className="font-medium text-ink">{traits.plan}</span> plan
          </>
        )}
        .
      </p>
    </div>
  );
}

function PropertyList({ json }: { json: string }) {
  const props = useMemo(() => {
    try {
      const o = JSON.parse(json || "{}");
      return o && typeof o === "object" ? Object.entries(o as Record<string, unknown>) : [];
    } catch {
      return [];
    }
  }, [json]);
  if (props.length === 0) return null;
  return (
    <div className="mt-1 flex flex-wrap gap-1">
      {props.slice(0, 6).map(([k, v]) => (
        <span key={k} className="rounded bg-surface-2 px-1.5 py-0.5 text-[11px] text-ink-3">
          <span className="font-mono">{k}</span>
          <span className="text-ink-4">: </span>
          <span className="font-mono text-ink-2">{formatTrait(v)}</span>
        </span>
      ))}
    </div>
  );
}

/** Number of keys in a properties blob; 0 for malformed or empty JSON. */
function countProps(json: string): number {
  try {
    const o = JSON.parse(json || "{}");
    return o && typeof o === "object" ? Object.keys(o as object).length : 0;
  } catch {
    return 0;
  }
}

function formatTrait(v: unknown): string {
  if (v === null || v === undefined) return "—";
  if (typeof v === "object") return JSON.stringify(v);
  return String(v);
}

function relativeTime(d: Date): string {
  const mins = Math.floor((Date.now() - d.getTime()) / 60_000);
  if (mins < 1) return "just now";
  if (mins < 60) return `${mins}m ago`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs}h ago`;
  return `${Math.floor(hrs / 24)}d ago`;
}
