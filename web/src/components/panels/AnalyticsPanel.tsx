"use client";

import { useState } from "react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Button, Card, Input, SkeletonRows } from "@/components/ui";
import { useEventSchemas, useFunnel, useRetention } from "@/lib/api";

export function AnalyticsPanel({ tenantId }: { tenantId: string }) {
  const schemas = useEventSchemas(tenantId);
  const [steps, setSteps] = useState<string[]>(["page_viewed", "checkout_started"]);
  const [ranSteps, setRanSteps] = useState<string[]>([]);
  const funnel = useFunnel(tenantId, ranSteps, ranSteps.length >= 2);
  const retention = useRetention(tenantId);
  const eventNames = schemas.data?.schemas.map((s) => s.eventName) ?? [];
  const maxUsers = Number(funnel.data?.steps[0]?.users ?? 0n);

  return (
    <div className="space-y-6">
      <Card title="Funnel — ordered conversion (last 30 days, 24h window)">
        <div className="flex flex-wrap items-center gap-2">
          {steps.map((s, i) => (
            <span key={i} className="flex items-center gap-1">
              {i > 0 && <span className="text-ink-4">→</span>}
              <Input
                className="max-w-44"
                list="event-names"
                placeholder={`step ${i + 1} event`}
                value={s}
                onChange={(e) => setSteps(steps.map((v, j) => (j === i ? e.target.value : v)))}
              />
              {steps.length > 2 && (
                <button
                  onClick={() => setSteps(steps.filter((_, j) => j !== i))}
                  className="text-xs text-ink-4 hover:text-danger-fg"
                >
                  ×
                </button>
              )}
            </span>
          ))}
          <datalist id="event-names">
            {eventNames.map((n) => (
              <option key={n} value={n} />
            ))}
          </datalist>
          {steps.length < 8 && (
            <Button variant="secondary" onClick={() => setSteps([...steps, ""])}>
              + Step
            </Button>
          )}
          <Button
            onClick={() => setRanSteps(steps.map((s) => s.trim()).filter(Boolean))}
            disabled={steps.filter((s) => s.trim()).length < 2 || funnel.isFetching}
          >
            {funnel.isFetching ? "Running…" : "Run funnel"}
          </Button>
        </div>

        {funnel.error && <p className="mt-3 text-xs text-danger-fg">{String(funnel.error)}</p>}
        {funnel.data && (
          <div className="mt-5 space-y-3">
            {funnel.data.steps.map((s, i) => {
              const users = Number(s.users);
              const width = maxUsers > 0 ? Math.max((users / maxUsers) * 100, users > 0 ? 2 : 0) : 0;
              return (
                <div key={i} title={`${s.eventName}: ${users} users`}>
                  <div className="mb-1 flex items-baseline justify-between text-xs">
                    <span className="font-medium text-ink-2">
                      {i + 1}. {s.eventName}
                    </span>
                    <span className="text-ink-3">
                      {users} users
                      {i > 0 && ` · ${(s.conversion * 100).toFixed(0)}% of step 1`}
                    </span>
                  </div>
                  <div className="h-5 rounded-r bg-surface-2">
                    <div
                      className="h-5 rounded-r bg-brand transition-all"
                      style={{ width: `${width}%` }}
                    />
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </Card>

      <Card title="Retention — daily cohorts (first seen → active again)">
        {retention.isLoading && <SkeletonRows rows={3} />}
        {retention.data?.cohorts.length === 0 && (
          <p className="rounded-lg border border-dashed border-line p-4 text-center text-sm text-ink-3">
            No cohorts yet — retention fills in as identified users return on later days.
          </p>
        )}
        {retention.data && retention.data.cohorts.length > 0 && (
          <div className="overflow-x-auto">
            <table className="w-full border-separate border-spacing-0.5 text-xs">
              <thead>
                <tr className="text-ink-3">
                  <th className="px-2 py-1 text-left font-medium">Cohort</th>
                  <th className="px-2 py-1 text-right font-medium">Users</th>
                  {retention.data.cohorts[0].retained.map((_, d) => (
                    <th key={d} className="px-1 py-1 text-center font-medium">
                      d{d}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {retention.data.cohorts.map((c) => {
                  const size = Number(c.size);
                  return (
                    <tr key={String(c.cohortDate?.seconds ?? Math.random())}>
                      <td className="whitespace-nowrap px-2 py-1 text-ink-2">
                        {c.cohortDate ? timestampDate(c.cohortDate).toLocaleDateString() : ""}
                      </td>
                      <td className="px-2 py-1 text-right text-ink-3">{size}</td>
                      {c.retained.map((r, d) => {
                        const users = Number(r);
                        const frac = size > 0 ? users / size : 0;
                        return (
                          <td
                            key={d}
                            title={`day ${d}: ${users} of ${size} (${(frac * 100).toFixed(0)}%)`}
                            className="min-w-9 rounded px-1 py-1 text-center text-ink"
                            style={{ backgroundColor: `rgba(201, 100, 66, ${0.75 * frac})` }}
                          >
                            {users > 0 ? users : ""}
                          </td>
                        );
                      })}
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}

