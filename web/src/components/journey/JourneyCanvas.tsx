"use client";

// Visual journey graph. The stored definition is already a node graph —
// {"start": "n1", "nodes": {...}} — so this renders the real thing rather than
// a decorative approximation: what you see is exactly what the worker executes.
//
// Read-only by design for now. Editing stays in the linear builder, which is
// faster for the common case (a few steps); the canvas is what makes a journey
// legible at a glance and demo-able.
import {
  Background,
  BackgroundVariant,
  Controls,
  Handle,
  type Edge,
  type Node,
  type NodeProps,
  Position,
  ReactFlow,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import { Clock, GitBranch, Mail, MessageSquare, Send, Smartphone, Webhook } from "lucide-react";
import { useMemo } from "react";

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

const CHANNEL_ICONS: Record<string, typeof Mail> = {
  email: Mail,
  sms: MessageSquare,
  telegram: Send,
  push: Smartphone,
  webhook: Webhook,
};

type DefNode = {
  type: string;
  channel?: string;
  subject?: string;
  body?: string;
  minutes?: number;
  trait?: string;
  op?: string;
  value?: unknown;
  next?: string;
  then?: string;
  else?: string;
};
type Definition = { start: string; nodes: Record<string, DefNode> };

// --- custom nodes -----------------------------------------------------------

const shell =
  "min-w-[190px] max-w-[230px] rounded-xl border bg-surface px-3 py-2.5 shadow-sm transition-colors";

function StartNode({ data }: NodeProps) {
  return (
    <div className="rounded-full border border-brand/40 bg-brand-tint px-3.5 py-1.5 text-xs font-semibold text-brand-hover">
      {String(data.label)}
      <Handle type="source" position={Position.Bottom} className="!bg-brand !border-brand" />
    </div>
  );
}

function SendNode({ data }: NodeProps) {
  const channel = String(data.channel ?? "email");
  const Icon = CHANNEL_ICONS[channel] ?? Send;
  return (
    <div className={`${shell} border-line-3`}>
      <Handle type="target" position={Position.Top} className="!bg-ink-4 !border-ink-4" />
      <div className="flex items-center gap-1.5 text-brand-hover">
        <Icon className="h-3.5 w-3.5" strokeWidth={2} />
        <span className="text-[11px] font-semibold uppercase tracking-wider">Send · {channel}</span>
      </div>
      {data.subject ? (
        <p className="mt-1 truncate text-xs font-medium text-ink">{String(data.subject)}</p>
      ) : null}
      <p className="mt-0.5 line-clamp-2 text-xs text-ink-3">{String(data.body ?? "")}</p>
      <Handle type="source" position={Position.Bottom} className="!bg-ink-4 !border-ink-4" />
    </div>
  );
}

function WaitNode({ data }: NodeProps) {
  const minutes = Number(data.minutes ?? 0);
  return (
    <div className={`${shell} border-warn-line`}>
      <Handle type="target" position={Position.Top} className="!bg-ink-4 !border-ink-4" />
      <div className="flex items-center gap-1.5 text-warn-fg">
        <Clock className="h-3.5 w-3.5" strokeWidth={2} />
        <span className="text-[11px] font-semibold uppercase tracking-wider">Wait</span>
      </div>
      <p className="mt-1 text-xs text-ink-2">{humanDuration(minutes)}</p>
      <Handle type="source" position={Position.Bottom} className="!bg-ink-4 !border-ink-4" />
    </div>
  );
}

function BranchNode({ data }: NodeProps) {
  const op = String(data.op ?? "");
  const value = data.value;
  return (
    <div className={`${shell} border-line-3`}>
      <Handle type="target" position={Position.Top} className="!bg-ink-4 !border-ink-4" />
      <div className="flex items-center gap-1.5 text-ink-2">
        <GitBranch className="h-3.5 w-3.5" strokeWidth={2} />
        <span className="text-[11px] font-semibold uppercase tracking-wider">Branch</span>
      </div>
      <p className="mt-1 text-xs text-ink">
        <span className="font-medium">{String(data.trait ?? "")}</span>{" "}
        <span className="text-ink-3">{OP_LABELS[op] ?? op}</span>{" "}
        {value !== undefined && value !== null && (
          <span className="font-medium">{String(value)}</span>
        )}
      </p>
      <Handle
        id="then"
        type="source"
        position={Position.Bottom}
        style={{ left: "30%" }}
        className="!bg-ok-fg !border-ok-fg"
      />
      <Handle
        id="else"
        type="source"
        position={Position.Bottom}
        style={{ left: "70%" }}
        className="!bg-ink-4 !border-ink-4"
      />
    </div>
  );
}

function EndNode({ data }: NodeProps) {
  return (
    <div className="rounded-full border border-line-3 bg-surface-2 px-3 py-1 text-[11px] font-medium text-ink-3">
      <Handle type="target" position={Position.Top} className="!bg-ink-4 !border-ink-4" />
      {String(data.label ?? "Journey ends")}
    </div>
  );
}

const nodeTypes = {
  start: StartNode,
  send: SendNode,
  wait: WaitNode,
  branch: BranchNode,
  end: EndNode,
};

function humanDuration(minutes: number): string {
  if (minutes % 1440 === 0 && minutes >= 1440) {
    const d = minutes / 1440;
    return `${d} day${d === 1 ? "" : "s"}`;
  }
  if (minutes % 60 === 0 && minutes >= 60) {
    const h = minutes / 60;
    return `${h} hour${h === 1 ? "" : "s"}`;
  }
  return `${minutes} minute${minutes === 1 ? "" : "s"}`;
}

// --- layout -----------------------------------------------------------------

const ROW = 116;
const COL = 260;

/**
 * Lays the graph out by walking it from `start`. Definitions are validated
 * acyclic server-side, so a depth-first walk terminates; `seen` still guards
 * against a hand-edited definition to avoid hanging the console.
 *
 * Branch arms fan out left (then) and right (else) and their depth continues
 * downward, which keeps the common shape — a mostly linear flow with one
 * decision — readable without pulling in a general graph-layout dependency.
 */
function layout(def: Definition, triggerLabel: string): { nodes: Node[]; edges: Edge[] } {
  const nodes: Node[] = [];
  const edges: Edge[] = [];
  const seen = new Set<string>();

  nodes.push({
    id: "__start",
    type: "start",
    position: { x: 0, y: 0 },
    data: { label: triggerLabel },
    draggable: false,
  });

  let endCount = 0;
  const addEnd = (fromId: string, depth: number, x: number, handle?: string, label?: string) => {
    const id = `__end${endCount++}`;
    nodes.push({
      id,
      type: "end",
      position: { x, y: (depth + 1) * ROW },
      data: { label: "Journey ends" },
      draggable: false,
    });
    edges.push({ id: `${fromId}-${id}`, source: fromId, target: id, sourceHandle: handle, label });
  };

  const walk = (id: string | undefined, depth: number, x: number, from: string, handle?: string, edgeLabel?: string) => {
    if (!id) {
      addEnd(from, depth - 1, x, handle, edgeLabel);
      return;
    }
    const n = def.nodes[id];
    if (!n || seen.has(id)) return;
    seen.add(id);

    nodes.push({
      id,
      type: n.type,
      position: { x, y: depth * ROW },
      data: { ...n },
      draggable: false,
    });
    edges.push({
      id: `${from}-${id}`,
      source: from,
      target: id,
      sourceHandle: handle,
      label: edgeLabel,
      animated: true,
    });

    if (n.type === "branch") {
      walk(n.then, depth + 1, x - COL / 1.6, id, "then", "yes");
      walk(n.else, depth + 1, x + COL / 1.6, id, "else", "no");
    } else {
      walk(n.next, depth + 1, x, id);
    }
  };

  walk(def.start, 1, 0, "__start");
  return { nodes, edges };
}

// --- component --------------------------------------------------------------

export default function JourneyCanvas({
  definitionJson,
  triggerLabel = "Enters segment",
  height = 440,
}: {
  definitionJson: string;
  triggerLabel?: string;
  height?: number;
}) {
  const graph = useMemo(() => {
    try {
      const def = JSON.parse(definitionJson) as Definition;
      if (!def?.nodes || !def.start) return null;
      return layout(def, triggerLabel);
    } catch {
      return null;
    }
  }, [definitionJson, triggerLabel]);

  if (!graph) {
    return (
      <p className="rounded-lg border border-dashed border-line p-4 text-center text-xs text-ink-3">
        This journey has no steps to draw yet.
      </p>
    );
  }

  return (
    <div
      style={{ height }}
      className="overflow-hidden rounded-lg border border-line-2 bg-canvas"
      // React Flow's own styles are scoped; these variables tint its chrome to
      // the design system in both themes.
    >
      <ReactFlow
        nodes={graph.nodes}
        edges={graph.edges}
        nodeTypes={nodeTypes}
        fitView
        fitViewOptions={{ padding: 0.12, maxZoom: 1 }}
        proOptions={{ hideAttribution: true }}
        nodesConnectable={false}
        nodesDraggable={false}
        edgesFocusable={false}
        panOnScroll
        zoomOnDoubleClick={false}
        // Chrome (controls, edge labels) is themed in globals.css — Tailwind
        // arbitrary variants can't express `.react-flow__x` because `_` means
        // space inside them.
      >
        <Background variant={BackgroundVariant.Dots} gap={18} size={1} className="!bg-canvas" />
        <Controls showInteractive={false} className="!shadow-sm" />
      </ReactFlow>
    </div>
  );
}
