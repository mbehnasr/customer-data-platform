"use client";

import { useState } from "react";
import { Badge, Button, Card, Input } from "@/components/ui";
import { TraitAggregation } from "@/gen/cdp/admin/v1/admin_pb";
import { useComputedTraits, useCreateComputedTrait, useDeleteComputedTrait } from "@/lib/api";

const AGG_LABELS: Record<number, string> = {
  [TraitAggregation.COUNT]: "count",
  [TraitAggregation.SUM]: "sum",
  [TraitAggregation.MIN]: "min",
  [TraitAggregation.MAX]: "max",
};

export function ComputedTraitsPanel({ tenantId }: { tenantId: string }) {
  const traits = useComputedTraits(tenantId);
  const create = useCreateComputedTrait(tenantId);
  const remove = useDeleteComputedTrait(tenantId);
  const [name, setName] = useState("");
  const [eventName, setEventName] = useState("");
  const [aggregation, setAggregation] = useState<number>(TraitAggregation.SUM);
  const [property, setProperty] = useState("");
  const [windowDays, setWindowDays] = useState(0);

  return (
    <Card title="Computed traits">
      <p className="mb-3 text-xs text-ink-3">
        Rollups over event history, refreshed every minute onto profile traits — segments can
        filter on them like any other trait.
      </p>
      <ul className="space-y-2">
        {traits.data?.computedTraits.map((t) => (
          <li
            key={t.id}
            className="flex items-center justify-between gap-3 rounded-lg border border-line px-3.5 py-2.5"
          >
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span className="font-medium text-ink">{t.name}</span>
              <span className="text-ink-4">=</span>
              <Badge className="bg-brand-tint text-brand-hover">
                {AGG_LABELS[t.aggregation]}
                {t.aggregation !== TraitAggregation.COUNT && `(${t.property})`}
              </Badge>
              <span className="text-xs text-ink-3">
                over {t.eventName}
                {t.windowDays > 0 ? `, last ${t.windowDays}d` : ""}
              </span>
            </div>
            <button
              onClick={() => remove.mutate(t.id)}
              className="text-xs text-ink-4 hover:text-danger-fg"
            >
              remove
            </button>
          </li>
        ))}
      </ul>

      <div className="mt-4 flex flex-wrap items-center gap-2 border-t border-line-2 pt-4">
        <Input
          className="max-w-36"
          placeholder="trait, e.g. total_spend"
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <select
          value={aggregation}
          onChange={(e) => setAggregation(Number(e.target.value))}
          className="rounded-lg border border-line-3 bg-surface px-2 py-2 text-sm outline-none"
        >
          {[
            TraitAggregation.COUNT,
            TraitAggregation.SUM,
            TraitAggregation.MIN,
            TraitAggregation.MAX,
          ].map((a) => (
            <option key={a} value={a}>
              {AGG_LABELS[a]}
            </option>
          ))}
        </select>
        {aggregation !== TraitAggregation.COUNT && (
          <Input
            className="max-w-36"
            placeholder="property, e.g. cart_value"
            value={property}
            onChange={(e) => setProperty(e.target.value)}
          />
        )}
        <label className="flex items-center gap-1.5 text-xs text-ink-2">
          over
          <Input
            className="max-w-40"
            placeholder="event name"
            value={eventName}
            onChange={(e) => setEventName(e.target.value)}
          />
          within
          <Input
            className="max-w-16"
            type="number"
            min={0}
            value={windowDays}
            onChange={(e) => setWindowDays(Number(e.target.value) || 0)}
          />
          days (0 = ever)
        </label>
        <Button
          onClick={() =>
            create.mutate(
              { name: name.trim(), eventName: eventName.trim(), aggregation, property: property.trim(), windowDays },
              { onSuccess: () => { setName(""); setEventName(""); setProperty(""); setWindowDays(0); } },
            )
          }
          disabled={
            create.isPending ||
            !name.trim() ||
            !eventName.trim() ||
            (aggregation !== TraitAggregation.COUNT && !property.trim())
          }
        >
          {create.isPending ? "Adding…" : "Add computed trait"}
        </Button>
      </div>
      {create.error && <p className="mt-2 text-xs text-danger-fg">{String(create.error)}</p>}
    </Card>
  );
}

