"use client";

// The console's landing view. Previously the first screen was "Sources & keys"
// — a configuration page — which told an operator nothing about whether their
// data platform was actually working. This answers that in one glance: volume,
// what's live, and what the pipeline just did.
//
// Everything here is real data from existing RPCs; nothing is mocked.
import { timestampDate } from "@bufbuild/protobuf/wkt";
import {
  Activity,
  BarChart3,
  CheckCircle2,
  Megaphone,
  Route,
  Send,
  Users,
  Workflow,
  XCircle,
} from "lucide-react";

import { CountUp, FadeIn, Stagger, StaggerItem } from "@/components/motion";
import { Badge, Card, EmptyState, Skeleton, StatTile } from "@/components/ui";
import { CampaignStatus } from "@/gen/cdp/campaign/v1/campaign_pb";
import { JourneyStatus } from "@/gen/cdp/journey/v1/journey_pb";
import {
  useCampaigns,
  useDeliveries,
  useJourneys,
  useProfiles,
  useSegments,
  useUsage,
} from "@/lib/api";

export function OverviewPanel({
  tenantId,
  onNavigate,
}: {
  tenantId: string;
  onNavigate?: (tab: string) => void;
}) {
  const usage = useUsage(tenantId);
  const profiles = useProfiles(tenantId, 0);
  const segments = useSegments(tenantId);
  const campaigns = useCampaigns(tenantId);
  const journeys = useJourneys(tenantId);
  const deliveries = useDeliveries(tenantId);

  const eventsThisMonth = Number(usage.data?.eventsThisMonth ?? 0n);
  const history = usage.data?.history ?? [];
  const profileCount = Number(profiles.data?.total ?? profiles.data?.profiles.length ?? 0);
  const activeCampaigns =
    campaigns.data?.campaigns.filter((c) => c.status === CampaignStatus.ACTIVE).length ?? 0;
  const activeJourneys =
    journeys.data?.journeys.filter((j) => j.status === JourneyStatus.ACTIVE).length ?? 0;
  const recent = deliveries.data?.deliveries.slice(0, 6) ?? [];
  const sent = deliveries.data?.deliveries.filter((d) => d.status === "sent").length ?? 0;
  const failed = deliveries.data?.deliveries.filter((d) => d.status === "failed").length ?? 0;

  const loading = usage.isLoading && profiles.isLoading;

  return (
    <div className="space-y-6">
      <Stagger className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StaggerItem>
          <StatTile
            label="Events this month"
            icon={Activity}
            hint={usage.data?.plan ? planHint(usage.data.plan.monthlyEventLimit, eventsThisMonth) : undefined}
          >
            {loading ? <Skeleton className="h-7 w-20" /> : <CountUp value={eventsThisMonth} />}
          </StatTile>
        </StaggerItem>
        <StaggerItem>
          <StatTile label="Profiles" icon={Users} hint="unified customers">
            {loading ? <Skeleton className="h-7 w-16" /> : <CountUp value={profileCount} />}
          </StatTile>
        </StaggerItem>
        <StaggerItem>
          <StatTile
            label="Segments"
            icon={BarChart3}
            hint={`${segments.data?.segments.length ?? 0} defined`}
          >
            {segments.isLoading ? (
              <Skeleton className="h-7 w-12" />
            ) : (
              <CountUp value={segments.data?.segments.length ?? 0} />
            )}
          </StatTile>
        </StaggerItem>
        <StaggerItem>
          <StatTile
            label="Live automations"
            icon={Workflow}
            hint={`${activeCampaigns} campaigns · ${activeJourneys} journeys`}
          >
            {campaigns.isLoading ? (
              <Skeleton className="h-7 w-12" />
            ) : (
              <CountUp value={activeCampaigns + activeJourneys} />
            )}
          </StatTile>
        </StaggerItem>
      </Stagger>

      <div className="grid gap-6 lg:grid-cols-[1.4fr_1fr]">
        <FadeIn delay={0.05}>
          <Card title="Event volume">
            {usage.isLoading && <Skeleton className="h-32 w-full" />}
            {!usage.isLoading && history.length === 0 && (
              <EmptyState icon={Activity} title="No events yet">
                Send your first event and this fills in. The onboarding snippet is on the
                Sources &amp; keys tab.
              </EmptyState>
            )}
            {history.length > 0 && <VolumeChart history={history} />}
          </Card>
        </FadeIn>

        <FadeIn delay={0.1}>
          <Card
            title="Recent deliveries"
            actions={
              deliveries.data && deliveries.data.deliveries.length > 0 ? (
                <span className="flex items-center gap-2 text-xs">
                  <span className="flex items-center gap-1 text-ok-fg">
                    <CheckCircle2 className="h-3.5 w-3.5" strokeWidth={2} />
                    {sent}
                  </span>
                  {failed > 0 && (
                    <span className="flex items-center gap-1 text-danger-fg">
                      <XCircle className="h-3.5 w-3.5" strokeWidth={2} />
                      {failed}
                    </span>
                  )}
                </span>
              ) : undefined
            }
          >
            {deliveries.isLoading && <Skeleton className="h-24 w-full" />}
            {!deliveries.isLoading && recent.length === 0 && (
              <EmptyState icon={Send} title="Nothing sent yet">
                When a campaign or journey delivers a message, it shows up here.
              </EmptyState>
            )}
            <ul className="space-y-1.5">
              {recent.map((d) => (
                <li key={d.id} className="flex items-baseline gap-2 text-sm">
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
                  <span className="truncate font-medium text-ink">{d.campaignName}</span>
                  <span className="truncate text-xs text-ink-3">→ {d.userId}</span>
                </li>
              ))}
            </ul>
          </Card>
        </FadeIn>
      </div>

      <FadeIn delay={0.15}>
        <Card title="Next steps">
          <div className="grid gap-3 sm:grid-cols-3">
            <NextStep
              icon={Users}
              title="Build an audience"
              done={(segments.data?.segments.length ?? 0) > 0}
              onClick={() => onNavigate?.("Segments")}
            >
              Group customers by traits and behaviour.
            </NextStep>
            <NextStep
              icon={Megaphone}
              title="Send a campaign"
              done={(campaigns.data?.campaigns.length ?? 0) > 0}
              onClick={() => onNavigate?.("Campaigns")}
            >
              Trigger a message when someone enters a segment.
            </NextStep>
            <NextStep
              icon={Route}
              title="Automate a journey"
              done={(journeys.data?.journeys.length ?? 0) > 0}
              onClick={() => onNavigate?.("Journeys")}
            >
              Multi-step flows with waits and branches.
            </NextStep>
          </div>
        </Card>
      </FadeIn>
    </div>
  );
}

function planHint(limit: bigint, used: number) {
  const cap = Number(limit);
  if (cap <= 0) return "unlimited plan";
  return `${Math.min(100, Math.round((used / cap) * 100))}% of plan quota`;
}

/** Monthly volume bars. Single-hue terracotta for magnitude, per DESIGN.md. */
function VolumeChart({ history }: { history: { month: string; events: bigint }[] }) {
  const max = Math.max(1, ...history.map((m) => Number(m.events)));
  return (
    <div className="flex h-36 items-end gap-3">
      {history.map((m) => {
        const n = Number(m.events);
        const pct = Math.max(2, (n / max) * 100);
        return (
          <div key={m.month} className="flex flex-1 flex-col items-center gap-2">
            <span className="text-[11px] tabular-nums text-ink-4">{n.toLocaleString()}</span>
            <div className="flex w-full flex-1 items-end">
              <div
                className="w-full rounded-t bg-brand/80 transition-[height] duration-500 ease-out"
                style={{ height: `${pct}%` }}
                title={`${n.toLocaleString()} events in ${m.month}`}
              />
            </div>
            <span className="text-[11px] tabular-nums text-ink-4">{m.month.slice(2)}</span>
          </div>
        );
      })}
    </div>
  );
}

function NextStep({
  icon: Icon,
  title,
  children,
  done,
  onClick,
}: {
  icon: React.ComponentType<{ className?: string; strokeWidth?: number }>;
  title: string;
  children: React.ReactNode;
  done: boolean;
  onClick?: () => void;
}) {
  return (
    <button
      onClick={onClick}
      className="group flex flex-col items-start gap-1 rounded-lg border border-line p-3.5 text-left transition duration-150 hover:border-brand/40 hover:bg-surface-2"
    >
      <span className="flex items-center gap-2">
        <span
          className={`flex h-7 w-7 items-center justify-center rounded-lg ${
            done ? "bg-ok-bg text-ok-fg" : "bg-brand-tint text-brand-hover"
          }`}
        >
          {done ? (
            <CheckCircle2 className="h-4 w-4" strokeWidth={2} />
          ) : (
            <Icon className="h-4 w-4" strokeWidth={1.75} />
          )}
        </span>
        <span className="text-sm font-medium text-ink">{title}</span>
      </span>
      <span className="text-xs text-ink-3">{children}</span>
    </button>
  );
}
