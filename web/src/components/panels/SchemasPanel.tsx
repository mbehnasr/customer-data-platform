"use client";

// Event catalog. The catalog is auto-registered by the processor, so this is
// the answer to "what is my app actually sending?" — a master/detail view:
// event names on the left, the selected event's property schema on the right.
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { BookOpen, Search } from "lucide-react";
import { useMemo, useState } from "react";

import { FadeIn } from "@/components/motion";
import { Badge, Card, EmptyState, Input, SkeletonRows } from "@/components/ui";
import { useEventSchemas } from "@/lib/api";

export function SchemasPanel({ tenantId }: { tenantId: string }) {
  const schemas = useEventSchemas(tenantId);
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<string | null>(null);

  const all = useMemo(() => schemas.data?.schemas ?? [], [schemas.data]);
  // Client-side filter: the catalog is a small, already-loaded list, so
  // filtering here is instant and avoids a round trip per keystroke.
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return all;
    return all.filter(
      (s) =>
        s.eventName.toLowerCase().includes(q) ||
        s.properties.some((p) => p.name.toLowerCase().includes(q)),
    );
  }, [all, query]);

  const current = filtered.find((s) => s.eventName === selected) ?? filtered[0] ?? null;

  return (
    <Card
      title="Event catalog"
      actions={
        all.length > 0 ? (
          <div className="relative w-56">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-4"
              strokeWidth={2}
            />
            <Input
              className="!py-1.5 pl-8 text-xs"
              placeholder="Search events or properties"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
          </div>
        ) : undefined
      }
    >
      {schemas.isLoading && <SkeletonRows rows={4} />}
      {!schemas.isLoading && all.length === 0 && (
        <EmptyState icon={BookOpen} title="No events yet">
          The catalog fills in automatically as events arrive — no schema to define up front.
        </EmptyState>
      )}
      {all.length > 0 && filtered.length === 0 && (
        <EmptyState icon={Search} title="No matches">
          Nothing in the catalog matches “{query}”.
        </EmptyState>
      )}

      {filtered.length > 0 && (
        <div className="grid gap-4 md:grid-cols-[minmax(0,1fr)_1.4fr]">
          {/* master: event names */}
          <ul className="space-y-1">
            {filtered.map((s) => {
              const active = current?.eventName === s.eventName;
              return (
                <li key={s.eventName}>
                  <button
                    onClick={() => setSelected(active ? null : s.eventName)}
                    className={`w-full rounded-lg px-3 py-2 text-left outline-none transition duration-150 ${
                      active ? "bg-brand-tint ring-1 ring-brand/40" : "hover:bg-surface-2"
                    }`}
                  >
                    <div className="flex items-baseline justify-between gap-2">
                      <span
                        className={`truncate font-mono text-xs ${
                          active ? "text-brand-hover" : "text-ink"
                        }`}
                      >
                        {s.eventName}
                      </span>
                      <span className="shrink-0 text-[11px] tabular-nums text-ink-4">
                        {Number(s.seenCount).toLocaleString()}
                      </span>
                    </div>
                    <span className="text-[11px] text-ink-4">
                      {s.properties.length} propert{s.properties.length === 1 ? "y" : "ies"}
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>

          {/* detail: the selected event's schema */}
          {current && (
            <FadeIn
              key={current.eventName}
              className="rounded-lg border border-line-2 bg-surface-2/40 p-4"
            >
              <h3 className="font-mono text-sm font-medium text-ink">{current.eventName}</h3>
              <div className="mt-1.5 flex flex-wrap gap-x-4 gap-y-1 text-xs text-ink-3">
                <span>
                  <span className="font-medium tabular-nums text-ink-2">
                    {Number(current.seenCount).toLocaleString()}
                  </span>{" "}
                  seen
                </span>
                {current.firstSeen && (
                  <span>first {timestampDate(current.firstSeen).toLocaleString()}</span>
                )}
                {current.lastSeen && (
                  <span>last {timestampDate(current.lastSeen).toLocaleString()}</span>
                )}
              </div>

              <p className="mt-4 text-xs font-semibold uppercase tracking-wider text-ink-3">
                Properties
              </p>
              {current.properties.length === 0 ? (
                <p className="mt-1.5 text-xs text-ink-4">
                  This event carries no properties — just its name.
                </p>
              ) : (
                <ul className="mt-1.5 space-y-1">
                  {current.properties.map((p) => (
                    <li
                      key={p.name}
                      className="flex items-center justify-between gap-3 rounded border border-line-2 bg-surface px-2.5 py-1.5"
                    >
                      <span className="truncate font-mono text-xs text-ink">{p.name}</span>
                      <Badge className="bg-surface-2 font-mono text-[11px] text-ink-2">
                        {p.type}
                      </Badge>
                    </li>
                  ))}
                </ul>
              )}
            </FadeIn>
          )}
        </div>
      )}
    </Card>
  );
}
