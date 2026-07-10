"use client";

import { Badge, Card, SkeletonRows } from "@/components/ui";
import { useEventSchemas } from "@/lib/api";

export function SchemasPanel({ tenantId }: { tenantId: string }) {
  const schemas = useEventSchemas(tenantId);

  return (
    <Card title="Event schema catalog">
      {schemas.isLoading && <SkeletonRows rows={4} />}
      {schemas.data?.schemas.length === 0 && (
        <p className="rounded-lg border border-dashed border-line p-4 text-center text-sm text-ink-3">
          No events seen yet — send one through the gateway.
        </p>
      )}
      <ul className="space-y-2.5">
        {schemas.data?.schemas.map((s) => (
          <li key={s.eventName} className="rounded-lg border border-line p-3.5">
            <div className="flex items-center justify-between">
              <span className="font-medium text-ink">{s.eventName}</span>
              <Badge className="bg-brand-tint text-brand-hover">{s.seenCount.toString()} seen</Badge>
            </div>
            {s.properties.length > 0 && (
              <div className="mt-2.5 flex flex-wrap gap-1.5">
                {s.properties.map((p) => (
                  <span
                    key={p.name}
                    className="rounded-md bg-surface-2 px-2 py-0.5 text-xs text-ink-2"
                  >
                    {p.name}
                    <span className="text-ink-4"> : {p.type}</span>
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
