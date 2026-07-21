"use client";

// Shared chart primitives. Before these, three surfaces (analytics funnels,
// the overview volume chart, the plan-usage chart) each hand-rolled bars with
// slightly different colours, spacing and number formatting. One grammar,
// applied per docs/design/UI_UX_ROADMAP.md and web/DESIGN.md:
//
//   * single-hue terracotta for magnitude — never a categorical palette
//   * direct labels instead of legends
//   * tabular-nums on every figure so columns align
//   * status colour only when it means something (a quota nearing its cap)
//
// Deliberately hand-rolled SVG/divs rather than a charting library: these are
// simple magnitude comparisons, and the bundle cost of a chart library is only
// worth paying where interaction (tooltips, brushing, zoom) earns it.
import { type ReactNode } from "react";

export function formatCount(n: number): string {
  return n.toLocaleString();
}

/** Compact axis label: 12.4k, 3.1M. */
export function formatCompact(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(n % 1_000_000 === 0 ? 0 : 1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(n % 1_000 === 0 ? 0 : 1)}k`;
  return String(n);
}

/**
 * Horizontal magnitude bar with a direct label — funnel steps, top lists.
 * `tone` is for meaning only (e.g. over-quota), not decoration.
 */
export function BarRow({
  label,
  value,
  max,
  hint,
  tone = "brand",
}: {
  label: ReactNode;
  value: number;
  max: number;
  hint?: ReactNode;
  tone?: "brand" | "danger";
}) {
  const pct = max > 0 ? Math.max(1.5, (value / max) * 100) : 0;
  return (
    <div className="space-y-1">
      <div className="flex items-baseline justify-between gap-3 text-sm">
        <span className="min-w-0 truncate text-ink-2">{label}</span>
        <span className="shrink-0 font-medium tabular-nums text-ink">{formatCount(value)}</span>
      </div>
      <div className="h-2 overflow-hidden rounded-full bg-surface-3">
        <div
          className={`h-full rounded-full transition-[width] duration-500 ease-out ${
            tone === "danger" ? "bg-danger-fg" : "bg-brand"
          }`}
          style={{ width: `${pct}%` }}
        />
      </div>
      {hint && <p className="text-xs text-ink-4">{hint}</p>}
    </div>
  );
}

/** Vertical bars over time — monthly volume, daily counts. */
export function ColumnChart({
  data,
  height = 132,
  emptyLabel = "No data yet",
}: {
  data: { label: string; value: number; title?: string }[];
  height?: number;
  emptyLabel?: string;
}) {
  if (data.length === 0) {
    return <p className="text-sm text-ink-3">{emptyLabel}</p>;
  }
  const max = Math.max(1, ...data.map((d) => d.value));
  return (
    <div className="flex items-end gap-3" style={{ height }}>
      {data.map((d) => (
        <div key={d.label} className="flex min-w-0 flex-1 flex-col items-center gap-1.5">
          <span className="text-[11px] tabular-nums text-ink-4">{formatCompact(d.value)}</span>
          <div className="flex w-full flex-1 items-end">
            <div
              className="w-full rounded-t bg-brand/80 transition-[height] duration-500 ease-out"
              style={{ height: `${Math.max(2, (d.value / max) * 100)}%` }}
              title={d.title ?? `${formatCount(d.value)} — ${d.label}`}
            />
          </div>
          <span className="w-full truncate text-center text-[11px] tabular-nums text-ink-4">
            {d.label}
          </span>
        </div>
      ))}
    </div>
  );
}

/** Quota / progress meter. Turns danger only as it approaches the cap. */
export function QuotaBar({ used, limit }: { used: number; limit: number }) {
  if (limit <= 0) return null;
  const pct = Math.min(100, (used / limit) * 100);
  return (
    <div className="h-2 overflow-hidden rounded-full bg-surface-3">
      <div
        className={`h-full rounded-full transition-[width] duration-500 ease-out ${
          pct >= 90 ? "bg-danger-fg" : "bg-brand"
        }`}
        style={{ width: `${pct}%` }}
      />
    </div>
  );
}
