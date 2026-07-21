"use client";

import { ScrollText } from "lucide-react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Badge, Card, EmptyState, SkeletonRows } from "@/components/ui";
import { useAuditLog } from "@/lib/api";

export function AuditPanel({ tenantId }: { tenantId: string }) {
  const audit = useAuditLog(tenantId);
  return (
    <Card title="Audit log">
      {audit.isLoading && <SkeletonRows rows={5} />}
      {audit.data?.entries.length === 0 && (
        <EmptyState icon={ScrollText} title="No activity yet">No recorded actions yet — mutations appear here as they happen.</EmptyState>
      )}
      <ul className="divide-y divide-line-2">
        {audit.data?.entries.map((e, i) => (
          <li key={i} className="flex flex-wrap items-baseline gap-x-2.5 gap-y-1 py-2 text-sm">
            <span className="w-40 shrink-0 text-xs tabular-nums text-ink-4">
              {e.at ? timestampDate(e.at).toLocaleString() : ""}
            </span>
            <Badge className="bg-brand-tint font-mono text-brand-hover">{e.action}</Badge>
            {e.entity && <span className="font-medium text-ink">{e.entity}</span>}
            <span className="ml-auto text-xs text-ink-3">
              {e.actor}
              <span className="text-ink-4"> · {e.actorKind === "operator" ? "operator" : "user"}</span>
            </span>
          </li>
        ))}
      </ul>
    </Card>
  );
}

