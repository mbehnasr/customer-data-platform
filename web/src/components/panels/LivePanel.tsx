"use client";

import { useEffect, useState } from "react";
import { Badge, Button, Card } from "@/components/ui";

type LiveEvent = {
  type: string;
  name?: string;
  event_id: string;
  user_id?: string;
  anonymous_id?: string;
  properties?: Record<string, unknown>;
  received_at: string;
};

export function LivePanel({ tenantId }: { tenantId: string }) {
  const [events, setEvents] = useState<LiveEvent[]>([]);
  const [paused, setPaused] = useState(false);
  const [connected, setConnected] = useState(false);

  useEffect(() => {
    if (paused) return;
    const es = new EventSource(`/live/events?tenant_id=${tenantId}`);
    es.onopen = () => setConnected(true);
    es.onerror = () => setConnected(false);
    es.onmessage = (m) => {
      try {
        const ev = JSON.parse(m.data) as LiveEvent;
        setEvents((prev) => [ev, ...prev].slice(0, 50));
      } catch {
        // ignore malformed frames
      }
    };
    return () => {
      es.close();
      setConnected(false);
    };
  }, [tenantId, paused]);

  return (
    <Card
      title="Live events"
      actions={
        <div className="flex items-center gap-2.5">
          <span className="flex items-center gap-1.5 text-xs text-ink-3">
            <span
              className={`h-2 w-2 rounded-full ${connected ? "bg-ok-bg0" : "bg-surface-3"}`}
            />
            {connected ? "streaming" : paused ? "paused" : "connecting…"}
          </span>
          <Button variant="secondary" onClick={() => setPaused(!paused)}>
            {paused ? "Resume" : "Pause"}
          </Button>
        </div>
      }
    >
      {events.length === 0 && (
        <p className="rounded-lg border border-dashed border-line p-4 text-center text-sm text-ink-3">
          Waiting for events — anything ingested for this workspace appears here instantly.
        </p>
      )}
      <ul className="space-y-2">
        {events.map((e) => (
          <li
            key={e.event_id}
            className="flex flex-wrap items-baseline gap-2 rounded-lg border border-line px-3.5 py-2 text-sm"
          >
            <span className="text-xs tabular-nums text-ink-4">
              {new Date(e.received_at).toLocaleTimeString()}
            </span>
            <Badge
              className={
                e.type === "identify"
                  ? "bg-warn-bg text-warn-fg"
                  : "bg-brand-tint text-brand-hover"
              }
            >
              {e.type}
            </Badge>
            {e.name && <span className="font-medium text-ink">{e.name}</span>}
            <span className="text-xs text-ink-3">
              {e.user_id ? `user ${e.user_id}` : e.anonymous_id ? `anon ${e.anonymous_id}` : ""}
            </span>
            {e.properties && Object.keys(e.properties).length > 0 && (
              <code className="ml-auto max-w-full overflow-x-auto rounded bg-surface-2 px-1.5 py-0.5 text-xs text-ink-2">
                {JSON.stringify(e.properties)}
              </code>
            )}
          </li>
        ))}
      </ul>
    </Card>
  );
}

