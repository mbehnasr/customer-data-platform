"use client";

import { GitBranch, Route } from "lucide-react";
import dynamic from "next/dynamic";
import { useState } from "react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Badge, Button, Card, EmptyState, Input, SkeletonRows } from "@/components/ui";
import { type Journey, JourneyStatus, Trigger } from "@/gen/cdp/journey/v1/journey_pb";
import {
  useCreateJourney,
  useDeleteJourney,
  useJourneyRuns,
  useJourneys,
  useSegments,
  useSetJourneyStatus,
} from "@/lib/api";

// React Flow only loads when a diagram is actually opened, keeping it out of
// the console's first-load bundle.
const JourneyCanvas = dynamic(() => import("@/components/journey/JourneyCanvas"), {
  ssr: false,
  loading: () => <div className="h-[340px] animate-pulse rounded-lg bg-surface-2" />,
});

const OP_LABELS: Record<string, string> = {
  eq: "=",
  neq: "≠",
  gt: ">",
  gte: "≥",
  lt: "<",
  lte: "≤",
  contains: "contains",
  exists: "exists",
  not_exists: "is missing",
};

const RUN_STATE_STYLES: Record<string, string> = {
  running: "bg-brand-tint text-brand-hover",
  waiting: "bg-warn-bg text-warn-fg",
  done: "bg-ok-bg text-ok-fg",
  exited: "bg-surface-2 text-ink-2",
  failed: "bg-danger-bg text-danger-fg",
};

// ---- builder step model (compiled to the node-graph JSON on submit) ----

type SendStep = { kind: "send"; channel: string; subject: string; body: string };
type WaitStep = { kind: "wait"; minutes: number };
type LinearStep = SendStep | WaitStep;
type BranchStep = {
  kind: "branch";
  trait: string;
  op: string;
  value: string;
  then: LinearStep[];
  otherwise: LinearStep[];
};
type Step = LinearStep | BranchStep;

function coerceValue(v: string): string | number {
  const n = Number(v);
  return v.trim() !== "" && !Number.isNaN(n) ? n : v;
}

// compileDefinition turns the builder's linear steps (with one optional
// trailing branch) into the {"start", "nodes"} graph the backend validates.
function compileDefinition(steps: Step[]): string {
  let counter = 0;
  const nodes: Record<string, Record<string, unknown>> = {};
  const nid = () => `n${++counter}`;
  const chain = (list: Step[]): string => {
    let first = "";
    let prev: Record<string, unknown> | null = null;
    for (const s of list) {
      const id = nid();
      let node: Record<string, unknown>;
      if (s.kind === "send") {
        node = { type: "send", channel: s.channel, subject: s.subject.trim(), body: s.body.trim(), next: "" };
      } else if (s.kind === "wait") {
        node = { type: "wait", minutes: s.minutes, next: "" };
      } else {
        node = { type: "branch", trait: s.trait.trim(), op: s.op };
        if (s.op !== "exists" && s.op !== "not_exists") node.value = coerceValue(s.value);
      }
      nodes[id] = node;
      if (prev) prev.next = id;
      if (!first) first = id;
      if (s.kind === "branch") {
        node.then = chain(s.then);
        node.else = chain(s.otherwise);
        prev = null;
      } else {
        prev = node;
      }
    }
    return first;
  };
  const start = chain(steps);
  return JSON.stringify({ start, nodes });
}

// describeDefinition renders compact chips for a stored definition, in node order.
function describeDefinition(defJson: string): string[] {
  try {
    const def = JSON.parse(defJson) as {
      nodes: Record<string, { type: string; channel?: string; minutes?: number; trait?: string; op?: string; value?: unknown }>;
    };
    return Object.keys(def.nodes)
      .sort((a, b) => Number(a.slice(1)) - Number(b.slice(1)))
      .map((id) => {
        const n = def.nodes[id];
        if (n.type === "send") return `send ${n.channel}`;
        if (n.type === "wait") return `wait ${n.minutes}m`;
        return `if ${n.trait} ${OP_LABELS[n.op ?? ""] ?? n.op}${n.value !== undefined ? ` ${String(n.value)}` : ""}`;
      });
  } catch {
    return [];
  }
}

export function JourneysPanel({ tenantId }: { tenantId: string }) {
  const journeys = useJourneys(tenantId);
  const segments = useSegments(tenantId);
  const segName = (id: string) =>
    segments.data?.segments.find((s) => s.id === id)?.name ?? id.slice(0, 8);

  return (
    <div className="space-y-6">
      <Card title="Journeys">
        {journeys.isLoading && <SkeletonRows rows={3} />}
        {journeys.data?.journeys.length === 0 && (
          <EmptyState icon={Route} title="No journeys yet">
            Build one below. A journey walks each user through send, wait, and branch
            steps after a segment transition.
          </EmptyState>
        )}
        <ul className="space-y-2.5">
          {journeys.data?.journeys.map((j) => (
            <JourneyRow key={j.id} journey={j} tenantId={tenantId} segmentName={segName(j.segmentId)} />
          ))}
        </ul>
      </Card>
      <JourneyBuilder tenantId={tenantId} />
    </div>
  );
}

function JourneyRow({
  journey,
  tenantId,
  segmentName,
}: {
  journey: Journey;
  tenantId: string;
  segmentName: string;
}) {
  const setStatus = useSetJourneyStatus(tenantId);
  const remove = useDeleteJourney(tenantId);
  const [showRuns, setShowRuns] = useState(false);
  const [showDiagram, setShowDiagram] = useState(false);
  const active = journey.status === JourneyStatus.ACTIVE;
  const chips = describeDefinition(journey.definitionJson);
  const counts = Object.entries(journey.runCounts).filter(([, n]) => n > 0);

  return (
    <li className="rounded-lg border border-line p-3.5">
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2.5">
            <span className="font-medium text-ink">{journey.name}</span>
            <Badge className={active ? "bg-ok-bg text-ok-fg" : "bg-surface-2 text-ink-2"}>
              {active ? "active" : "paused"}
            </Badge>
          </div>
          <p className="mt-1 text-xs text-ink-3">
            starts when a user {journey.trigger === Trigger.ON_ENTER ? "enters" : "exits"}{" "}
            <span className="font-medium text-ink-2">{segmentName}</span>
            {journey.exitOnSegmentExit && ", ends early if they leave"}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <Button variant="secondary" onClick={() => setShowDiagram((v) => !v)}>
            <GitBranch className="h-3.5 w-3.5" strokeWidth={2} />
            {showDiagram ? "Hide flow" : "Flow"}
          </Button>
          <Button variant="secondary" onClick={() => setShowRuns((v) => !v)}>
            {showRuns ? "Hide runs" : "Runs"}
          </Button>
          <Button
            variant="secondary"
            disabled={setStatus.isPending}
            onClick={() =>
              setStatus.mutate({
                journeyId: journey.id,
                status: active ? JourneyStatus.PAUSED : JourneyStatus.ACTIVE,
              })
            }
          >
            {active ? "Pause" : "Resume"}
          </Button>
          <Button
            variant="secondary"
            className="text-danger-fg"
            disabled={remove.isPending}
            onClick={() => remove.mutate(journey.id)}
          >
            Delete
          </Button>
        </div>
      </div>
      {showDiagram && (
        <div className="mt-3">
          <JourneyCanvas
            definitionJson={journey.definitionJson}
            triggerLabel={`${journey.trigger === Trigger.ON_ENTER ? "Enters" : "Exits"} ${segmentName}`}
          />
        </div>
      )}
      {!showDiagram && chips.length > 0 && (
        <div className="mt-2 flex flex-wrap items-center gap-1.5">
          {chips.map((c, i) => (
            <span key={i} className="flex items-center gap-1.5 text-xs text-ink-2">
              {i > 0 && <span className="text-ink-4">→</span>}
              <span className="rounded bg-surface-2 px-1.5 py-0.5">{c}</span>
            </span>
          ))}
        </div>
      )}
      {counts.length > 0 && (
        <div className="mt-2 flex flex-wrap gap-1.5">
          {counts.map(([state, n]) => (
            <Badge key={state} className={RUN_STATE_STYLES[state] ?? "bg-surface-2 text-ink-2"}>
              {n} {state}
            </Badge>
          ))}
        </div>
      )}
      {showRuns && <RunList tenantId={tenantId} journeyId={journey.id} />}
    </li>
  );
}

function RunList({ tenantId, journeyId }: { tenantId: string; journeyId: string }) {
  const runs = useJourneyRuns(tenantId, journeyId);
  if (runs.isLoading) return <SkeletonRows rows={2} />;
  if (!runs.data?.runs.length) {
    return <p className="mt-2 text-xs text-ink-3">No runs yet — waiting for segment transitions.</p>;
  }
  return (
    <ul className="mt-2 space-y-1 border-t border-line-2 pt-2">
      {runs.data.runs.map((r) => (
        <li key={r.id} className="flex flex-wrap items-baseline gap-2 text-xs">
          <span className="tabular-nums text-ink-4">
            {r.enteredAt ? timestampDate(r.enteredAt).toLocaleTimeString() : ""}
          </span>
          <Badge className={RUN_STATE_STYLES[r.state] ?? "bg-surface-2 text-ink-2"}>{r.state}</Badge>
          <span className="font-medium text-ink-2">{r.userId}</span>
          {r.state === "waiting" && r.wakeAt && (
            <span className="text-ink-3">
              resumes {timestampDate(r.wakeAt).toLocaleTimeString()}
            </span>
          )}
          {r.detail && <span className="truncate text-ink-3">{r.detail}</span>}
        </li>
      ))}
    </ul>
  );
}

// ---- builder ----

const newSend = (): SendStep => ({ kind: "send", channel: "email", subject: "", body: "" });
const newWait = (): WaitStep => ({ kind: "wait", minutes: 60 });

function JourneyBuilder({ tenantId }: { tenantId: string }) {
  const segments = useSegments(tenantId);
  const create = useCreateJourney(tenantId);
  const [name, setName] = useState("");
  const [segmentId, setSegmentId] = useState("");
  const [trigger, setTrigger] = useState<number>(Trigger.ON_ENTER);
  const [exitOnLeave, setExitOnLeave] = useState(false);
  const [steps, setSteps] = useState<Step[]>([newSend()]);

  const hasBranch = steps.some((s) => s.kind === "branch");
  const stepsValid =
    steps.length > 0 &&
    steps.every((s) => {
      if (s.kind === "send") return s.body.trim() !== "";
      if (s.kind === "wait") return s.minutes > 0;
      return (
        s.trait.trim() !== "" &&
        [...s.then, ...s.otherwise].every((a) =>
          a.kind === "send" ? a.body.trim() !== "" : a.minutes > 0,
        )
      );
    });

  const submit = () =>
    create.mutate(
      {
        name: name.trim(),
        segmentId,
        trigger,
        exitOnSegmentExit: exitOnLeave,
        definitionJson: compileDefinition(steps),
      },
      {
        onSuccess: () => {
          setName("");
          setSteps([newSend()]);
        },
      },
    );

  return (
    <Card title="New journey">
      <div className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <Input
            className="max-w-56"
            placeholder="Journey name"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <label className="flex items-center gap-1.5 text-xs text-ink-2">
            starts when a user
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
          </label>
          {trigger === Trigger.ON_ENTER && (
            <label className="flex items-center gap-1.5 text-xs text-ink-2">
              <input
                type="checkbox"
                checked={exitOnLeave}
                onChange={(e) => setExitOnLeave(e.target.checked)}
                className="accent-brand"
              />
              end early if they leave the segment
            </label>
          )}
        </div>

        <div className="grid gap-4 lg:grid-cols-2">
          <StepList steps={steps} onChange={(s) => setSteps(s)} allowBranch={!hasBranch} />
          {/* Live preview: the same compiler that builds the payload feeds the
              canvas, so what you see here is what gets saved and executed. */}
          <div className="space-y-1.5">
            <p className="text-xs font-semibold uppercase tracking-wider text-ink-3">Preview</p>
            <JourneyCanvas
              definitionJson={compileDefinition(steps)}
              triggerLabel={
                segmentId
                  ? `${trigger === Trigger.ON_ENTER ? "Enters" : "Exits"} ${
                      segments.data?.segments.find((x) => x.id === segmentId)?.name ?? "segment"
                    }`
                  : "Segment transition"
              }
              height={320}
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2 border-t border-line-2 pt-3">
          <p className="text-xs text-ink-4">
            Templates work in messages: {"{{.Traits.email}}"}, {"{{.UserID}}"}, {"{{.Journey}}"}.
          </p>
          <div className="flex-1" />
          <Button onClick={submit} disabled={create.isPending || !name.trim() || !segmentId || !stepsValid}>
            {create.isPending ? "Creating…" : "Create journey"}
          </Button>
        </div>
        {create.error && <p className="text-xs text-danger-fg">{String(create.error)}</p>}
      </div>
    </Card>
  );
}

// StepList renders the top-level steps; a branch may only close the journey.
function StepList({
  steps,
  onChange,
  allowBranch,
}: {
  steps: Step[];
  onChange: (steps: Step[]) => void;
  allowBranch: boolean;
}) {
  const update = (i: number, s: Step) => onChange(steps.map((x, j) => (j === i ? s : x)));
  const remove = (i: number) => onChange(steps.filter((_, j) => j !== i));

  return (
    <div className="space-y-2">
      {steps.map((s, i) => (
        <div key={i} className="rounded-lg border border-line-2 bg-surface-2/50 p-3">
          <div className="mb-2 flex items-center justify-between">
            <span className="text-xs font-semibold uppercase tracking-wider text-ink-3">
              {i + 1}. {s.kind === "send" ? "Send message" : s.kind === "wait" ? "Wait" : "Branch"}
            </span>
            <button onClick={() => remove(i)} className="text-xs text-ink-4 hover:text-danger-fg">
              Remove
            </button>
          </div>
          {s.kind === "send" && <SendEditor step={s} onChange={(x) => update(i, x)} />}
          {s.kind === "wait" && <WaitEditor step={s} onChange={(x) => update(i, x)} />}
          {s.kind === "branch" && <BranchEditor step={s} onChange={(x) => update(i, x)} />}
        </div>
      ))}
      <div className="flex gap-2">
        <Button variant="secondary" onClick={() => onChange([...steps, newSend()])}>
          + Send
        </Button>
        <Button variant="secondary" onClick={() => onChange([...steps, newWait()])}>
          + Wait
        </Button>
        {allowBranch && (
          <Button
            variant="secondary"
            onClick={() =>
              onChange([
                ...steps,
                { kind: "branch", trait: "", op: "gte", value: "", then: [newSend()], otherwise: [] },
              ])
            }
          >
            + Branch
          </Button>
        )}
      </div>
    </div>
  );
}

function SendEditor({ step, onChange }: { step: SendStep; onChange: (s: SendStep) => void }) {
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <label className="flex items-center gap-1.5 text-xs text-ink-2">
          via
          <select
            value={step.channel}
            onChange={(e) => onChange({ ...step, channel: e.target.value })}
            className="rounded-lg border border-line-3 bg-surface px-2 py-1.5 text-sm outline-none"
          >
            <option value="email">email</option>
            <option value="sms">sms</option>
            <option value="telegram">telegram</option>
            <option value="push">push</option>
            <option value="webhook">webhook</option>
          </select>
        </label>
        {step.channel === "email" && (
          <Input
            className="max-w-72"
            placeholder="Subject (optional)"
            value={step.subject}
            onChange={(e) => onChange({ ...step, subject: e.target.value })}
          />
        )}
      </div>
      <textarea
        placeholder="Message body"
        value={step.body}
        onChange={(e) => onChange({ ...step, body: e.target.value })}
        rows={2}
        className="w-full rounded-lg border border-line-3 bg-surface px-3 py-2 text-sm text-ink outline-none transition placeholder:text-ink-4 focus:border-brand focus:ring-2 focus:ring-brand/20"
      />
    </div>
  );
}

function WaitEditor({ step, onChange }: { step: WaitStep; onChange: (s: WaitStep) => void }) {
  return (
    <label className="flex items-center gap-1.5 text-xs text-ink-2">
      wait
      <Input
        className="max-w-24"
        type="number"
        min={1}
        value={step.minutes}
        onChange={(e) => onChange({ ...step, minutes: Number(e.target.value) || 0 })}
      />
      minutes before the next step
    </label>
  );
}

function BranchEditor({ step, onChange }: { step: BranchStep; onChange: (s: BranchStep) => void }) {
  const needsValue = step.op !== "exists" && step.op !== "not_exists";
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2 text-xs text-ink-2">
        if trait
        <Input
          className="max-w-40"
          placeholder="e.g. total_spend"
          value={step.trait}
          onChange={(e) => onChange({ ...step, trait: e.target.value })}
        />
        <select
          value={step.op}
          onChange={(e) => onChange({ ...step, op: e.target.value })}
          className="rounded-lg border border-line-3 bg-surface px-2 py-1.5 text-sm outline-none"
        >
          {Object.entries(OP_LABELS).map(([op, label]) => (
            <option key={op} value={op}>
              {label}
            </option>
          ))}
        </select>
        {needsValue && (
          <Input
            className="max-w-32"
            placeholder="value"
            value={step.value}
            onChange={(e) => onChange({ ...step, value: e.target.value })}
          />
        )}
      </div>
      <div className="grid gap-3 md:grid-cols-2">
        <BranchArm
          label="If it matches"
          steps={step.then}
          onChange={(s) => onChange({ ...step, then: s })}
        />
        <BranchArm
          label="Otherwise"
          steps={step.otherwise}
          onChange={(s) => onChange({ ...step, otherwise: s })}
        />
      </div>
    </div>
  );
}

function BranchArm({
  label,
  steps,
  onChange,
}: {
  label: string;
  steps: LinearStep[];
  onChange: (steps: LinearStep[]) => void;
}) {
  const update = (i: number, s: LinearStep) => onChange(steps.map((x, j) => (j === i ? s : x)));
  const remove = (i: number) => onChange(steps.filter((_, j) => j !== i));
  return (
    <div className="rounded-lg border border-line-2 bg-surface p-2.5">
      <p className="mb-2 text-xs font-semibold uppercase tracking-wider text-ink-3">{label}</p>
      <div className="space-y-2">
        {steps.length === 0 && <p className="text-xs text-ink-4">Journey ends here.</p>}
        {steps.map((s, i) => (
          <div key={i} className="rounded border border-line-2 p-2">
            <div className="mb-1.5 flex items-center justify-between">
              <span className="text-[11px] uppercase tracking-wider text-ink-4">
                {s.kind === "send" ? "Send" : "Wait"}
              </span>
              <button onClick={() => remove(i)} className="text-xs text-ink-4 hover:text-danger-fg">
                Remove
              </button>
            </div>
            {s.kind === "send" ? (
              <SendEditor step={s} onChange={(x) => update(i, x)} />
            ) : (
              <WaitEditor step={s} onChange={(x) => update(i, x)} />
            )}
          </div>
        ))}
        <div className="flex gap-2">
          <button
            onClick={() => onChange([...steps, newSend()])}
            className="text-xs text-brand-hover hover:underline"
          >
            + send
          </button>
          <button
            onClick={() => onChange([...steps, newWait()])}
            className="text-xs text-brand-hover hover:underline"
          >
            + wait
          </button>
        </div>
      </div>
    </div>
  );
}
