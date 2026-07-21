"use client";

import { BarChart3, Loader2, Users } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Badge, Button, Card, EmptyState, Input, SkeletonRows, Spinner, useToast } from "@/components/ui";
import { type Segment, TraitOp } from "@/gen/cdp/segment/v1/segment_pb";
import { type SegmentDefinitionInit, useCreateSegment, useDeleteSegment, useEvaluateSegment, useSegmentMembers, useSegmentPreview, useSegments } from "@/lib/api";

const OP_LABELS: Record<TraitOp, string> = {
  [TraitOp.UNSPECIFIED]: "?",
  [TraitOp.EQ]: "=",
  [TraitOp.NEQ]: "≠",
  [TraitOp.CONTAINS]: "contains",
  [TraitOp.GT]: ">",
  [TraitOp.LT]: "<",
  [TraitOp.EXISTS]: "exists",
};

type TraitRule = { trait: string; op: TraitOp; value: string };
type EventRule = { eventName: string; minCount: number; withinDays: number; negate: boolean };

export function SegmentsPanel({ tenantId }: { tenantId: string }) {
  const segments = useSegments(tenantId);
  const [openId, setOpenId] = useState<string | null>(null);

  return (
    <div className="space-y-6">
      <Card title="Segments">
        {segments.isLoading && <SkeletonRows rows={3} />}
        {segments.data?.segments.length === 0 && (
          <EmptyState icon={BarChart3} title="No segments yet">
            No segments yet — define one below; membership recomputes every minute.
          </EmptyState>
        )}
        <ul className="space-y-2.5">
          {segments.data?.segments.map((s) => (
            <SegmentRow
              key={s.id}
              segment={s}
              tenantId={tenantId}
              open={openId === s.id}
              onToggle={() => setOpenId(openId === s.id ? null : s.id)}
            />
          ))}
        </ul>
      </Card>
      <SegmentBuilder tenantId={tenantId} />
    </div>
  );
}

function SegmentRow({
  segment,
  tenantId,
  open,
  onToggle,
}: {
  segment: Segment;
  tenantId: string;
  open: boolean;
  onToggle: () => void;
}) {
  const evaluate = useEvaluateSegment(tenantId);
  const remove = useDeleteSegment(tenantId);
  const toast = useToast();
  const members = useSegmentMembers(tenantId, open ? segment.id : null);
  const evaluated = segment.lastEvaluatedAt
    ? timestampDate(segment.lastEvaluatedAt).toLocaleString()
    : "never";

  return (
    <li className="rounded-lg border border-line p-3.5">
      <div className="flex items-center justify-between gap-3">
        <button onClick={onToggle} className="min-w-0 flex-1 text-left outline-none">
          <div className="flex items-center gap-2.5">
            <span className="font-medium text-ink">{segment.name}</span>
            <Badge className="bg-brand-tint text-brand-hover">
              {segment.memberCount.toString()} members
            </Badge>
          </div>
          {segment.description && (
            <p className="mt-0.5 text-xs text-ink-3">{segment.description}</p>
          )}
        </button>
        <div className="flex shrink-0 items-center gap-2">
          <span className="text-xs text-ink-4">evaluated {evaluated}</span>
          <Button
            variant="secondary"
            onClick={() =>
              evaluate.mutate(segment.id, {
                onSuccess: (r) => toast.push(`Evaluated — ${r.memberCount} members`),
                onError: (e) => toast.push(String(e), "error"),
              })
            }
            disabled={evaluate.isPending}
          >
            {evaluate.isPending ? <Spinner /> : "Evaluate now"}
          </Button>
          <Button
            variant="secondary"
            className="text-danger-fg"
            onClick={() =>
              remove.mutate(segment.id, { onSuccess: () => toast.push("Segment deleted") })
            }
            disabled={remove.isPending}
          >
            Delete
          </Button>
        </div>
      </div>

      <div className="mt-2.5 flex flex-wrap gap-1.5">
        {segment.definition?.traitConditions.map((tc, i) => (
          <span
            key={`t${i}`}
            className="rounded-md bg-surface-2 px-2 py-0.5 text-xs text-ink-2"
          >
            {tc.trait} {OP_LABELS[tc.op]}
            {tc.op !== TraitOp.EXISTS && <span className="text-ink-4"> {tc.value}</span>}
          </span>
        ))}
        {segment.definition?.eventConditions.map((ec, i) => (
          <span
            key={`e${i}`}
            className="rounded-md bg-warn-bg px-2 py-0.5 text-xs text-warn-fg"
          >
            {ec.negate ? "did not " : "did "}
            {ec.eventName} ≥{ec.minCount || 1}
            {ec.withinDays > 0 ? ` in ${ec.withinDays}d` : ""}
          </span>
        ))}
      </div>

      {evaluate.error && <p className="mt-2 text-xs text-danger-fg">{String(evaluate.error)}</p>}
      {open && (
        <div className="mt-3 border-t border-line-2 pt-3">
          {members.isLoading && <p className="text-sm text-ink-4">Loading members…</p>}
          {members.data?.userIds.length === 0 && (
            <p className="text-xs text-ink-3">No members in the last evaluation.</p>
          )}
          <div className="flex flex-wrap gap-1.5">
            {members.data?.userIds.map((u) => (
              <code key={u} className="rounded bg-surface-2 px-1.5 py-0.5 text-xs text-ink-2">
                {u}
              </code>
            ))}
          </div>
        </div>
      )}
    </li>
  );
}

/** Debounces a value so the preview fires on a pause, not on every keystroke. */
function useDebounced<T>(value: T, ms = 500): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setDebounced(value), ms);
    return () => clearTimeout(t);
  }, [value, ms]);
  return debounced;
}

function SegmentBuilder({ tenantId }: { tenantId: string }) {
  const create = useCreateSegment(tenantId);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [traits, setTraits] = useState<TraitRule[]>([]);
  const [events, setEvents] = useState<EventRule[]>([]);

  // One definition drives both the preview and the save, so the estimate can
  // never describe a different rule set than the one you create.
  const definition: SegmentDefinitionInit = useMemo(
    () => ({
      traitConditions: traits.filter((t) => t.trait.trim() !== ""),
      eventConditions: events.filter((e) => e.eventName.trim() !== ""),
    }),
    [traits, events],
  );
  const conditionCount =
    (definition.traitConditions?.length ?? 0) + (definition.eventConditions?.length ?? 0);
  const debouncedDefinition = useDebounced(definition);
  const preview = useSegmentPreview(tenantId, debouncedDefinition, conditionCount > 0);
  const settling =
    conditionCount > 0 &&
    (preview.isFetching || JSON.stringify(debouncedDefinition) !== JSON.stringify(definition));

  const submit = () => {
    create.mutate(
      { name: name.trim(), description: description.trim(), definition },
      {
        onSuccess: () => {
          setName("");
          setDescription("");
          setTraits([]);
          setEvents([]);
        },
      },
    );
  };

  return (
    <Card title="New segment">
      <div className="space-y-3">
        <div className="flex flex-wrap gap-2">
          <Input
            className="flex-1"
            placeholder="Segment name"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <Input
            className="flex-[2]"
            placeholder="Description (optional)"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
          />
        </div>

        <div className="space-y-2">
          {traits.map((t, i) => (
            <div key={i} className="flex flex-wrap items-center gap-2">
              <Input
                className="max-w-40"
                placeholder="trait, e.g. plan"
                value={t.trait}
                onChange={(e) => setTraits(patch(traits, i, { trait: e.target.value }))}
              />
              <select
                value={t.op}
                onChange={(e) =>
                  setTraits(patch(traits, i, { op: Number(e.target.value) as TraitOp }))
                }
                className="rounded-lg border border-line-3 bg-surface px-2 py-2 text-sm outline-none"
              >
                {[
                  TraitOp.EQ,
                  TraitOp.NEQ,
                  TraitOp.CONTAINS,
                  TraitOp.GT,
                  TraitOp.LT,
                  TraitOp.EXISTS,
                ].map((op) => (
                  <option key={op} value={op}>
                    {OP_LABELS[op]}
                  </option>
                ))}
              </select>
              {t.op !== TraitOp.EXISTS && (
                <Input
                  className="max-w-40"
                  placeholder="value"
                  value={t.value}
                  onChange={(e) => setTraits(patch(traits, i, { value: e.target.value }))}
                />
              )}
              <button
                onClick={() => setTraits(traits.filter((_, j) => j !== i))}
                className="text-xs text-ink-4 hover:text-danger-fg"
              >
                remove
              </button>
            </div>
          ))}
          {events.map((ev, i) => (
            <div key={i} className="flex flex-wrap items-center gap-2">
              <label className="flex items-center gap-1.5 text-xs text-ink-2">
                <input
                  type="checkbox"
                  checked={ev.negate}
                  onChange={(e) => setEvents(patch(events, i, { negate: e.target.checked }))}
                />
                did not
              </label>
              <Input
                className="max-w-44"
                placeholder="event, e.g. checkout"
                value={ev.eventName}
                onChange={(e) => setEvents(patch(events, i, { eventName: e.target.value }))}
              />
              <label className="flex items-center gap-1.5 text-xs text-ink-2">
                at least
                <Input
                  className="max-w-16"
                  type="number"
                  min={1}
                  value={ev.minCount}
                  onChange={(e) =>
                    setEvents(patch(events, i, { minCount: Number(e.target.value) || 1 }))
                  }
                />
                times, within
                <Input
                  className="max-w-16"
                  type="number"
                  min={0}
                  value={ev.withinDays}
                  onChange={(e) =>
                    setEvents(patch(events, i, { withinDays: Number(e.target.value) || 0 }))
                  }
                />
                days (0 = ever)
              </label>
              <button
                onClick={() => setEvents(events.filter((_, j) => j !== i))}
                className="text-xs text-ink-4 hover:text-danger-fg"
              >
                remove
              </button>
            </div>
          ))}
        </div>

        {/* Plain-language summary of the rule set: chips read as a sentence,
            so a builder full of inputs still has a legible "what am I making". */}
        {conditionCount > 0 && (
          <div className="flex flex-wrap items-center gap-1.5 rounded-lg border border-line-2 bg-surface-2/60 px-3 py-2">
            <span className="text-xs text-ink-3">Matches users where</span>
            {definition.traitConditions?.map((t, i) => (
              <span key={`t${i}`} className="flex items-center gap-1.5">
                {i > 0 && <span className="text-xs text-ink-4">and</span>}
                <span className="rounded bg-surface px-1.5 py-0.5 text-xs text-ink-2 ring-1 ring-line-2">
                  <span className="font-medium text-ink">{t.trait}</span>{" "}
                  {OP_LABELS[(t.op ?? TraitOp.EQ) as TraitOp]}
                  {t.op !== TraitOp.EXISTS && t.value ? ` ${t.value}` : ""}
                </span>
              </span>
            ))}
            {definition.eventConditions?.map((e, i) => (
              <span key={`e${i}`} className="flex items-center gap-1.5">
                {(i > 0 || (definition.traitConditions?.length ?? 0) > 0) && (
                  <span className="text-xs text-ink-4">and</span>
                )}
                <span className="rounded bg-surface px-1.5 py-0.5 text-xs text-ink-2 ring-1 ring-line-2">
                  {e.negate ? "did not do " : "did "}
                  <span className="font-medium text-ink">{e.eventName}</span>
                  {(e.minCount ?? 0) > 1 ? ` ≥${e.minCount}×` : ""}
                  {(e.withinDays ?? 0) > 0 ? ` in ${e.withinDays}d` : ""}
                </span>
              </span>
            ))}
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2 border-t border-line-2 pt-3">
          {/* Live audience estimate. Preview never writes membership, so this
              is safe to run against an unsaved draft on every pause. */}
          <span className="flex items-center gap-1.5 text-xs text-ink-3">
            {conditionCount === 0 ? (
              <>
                <Users className="h-3.5 w-3.5" strokeWidth={1.75} />
                Add a condition to estimate the audience
              </>
            ) : settling ? (
              <>
                <Loader2 className="h-3.5 w-3.5 animate-spin" strokeWidth={2} />
                Estimating…
              </>
            ) : preview.error ? (
              <span className="text-danger-fg">Estimate unavailable</span>
            ) : (
              <>
                <Users className="h-3.5 w-3.5 text-brand-hover" strokeWidth={1.75} />
                <span className="font-semibold tabular-nums text-ink">
                  {Number(preview.data?.matchingUsers ?? 0n).toLocaleString()}
                </span>
                {Number(preview.data?.matchingUsers ?? 0n) === 1 ? "user matches" : "users match"}
                {" right now"}
              </>
            )}
          </span>
          <div className="flex-1" />
          <Button
            variant="secondary"
            onClick={() => setTraits([...traits, { trait: "", op: TraitOp.EQ, value: "" }])}
          >
            + Trait rule
          </Button>
          <Button
            variant="secondary"
            onClick={() =>
              setEvents([...events, { eventName: "", minCount: 1, withinDays: 0, negate: false }])
            }
          >
            + Behavior rule
          </Button>
          <Button
            onClick={submit}
            disabled={create.isPending || !name.trim() || traits.length + events.length === 0}
          >
            {create.isPending ? "Creating…" : "Create segment"}
          </Button>
        </div>
        {create.error && <p className="text-xs text-danger-fg">{String(create.error)}</p>}
      </div>
    </Card>
  );
}

function patch<T>(arr: T[], i: number, update: Partial<T>): T[] {
  return arr.map((item, j) => (j === i ? { ...item, ...update } : item));
}

