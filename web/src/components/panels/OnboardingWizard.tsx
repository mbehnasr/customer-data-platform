"use client";

import { useEffect, useState } from "react";

import { Badge, Button, Card } from "@/components/ui";
import { useCreateApiKey, useSources } from "@/lib/api";

// OnboardingWizard walks a fresh workspace to its first event: API key →
// install snippet → live confirmation over the SSE stream.
export function OnboardingWizard({
  tenantId,
  initialKey,
  onDone,
}: {
  tenantId: string;
  initialKey: string | null; // one-time key from signup, if we just signed up
  onDone: () => void;
}) {
  const sources = useSources(tenantId);
  const createKey = useCreateApiKey();
  const [apiKey, setApiKey] = useState<string | null>(initialKey);
  const [gotEvent, setGotEvent] = useState(false);
  const sourceId = sources.data?.sources[0]?.id;

  // Watch the live stream: the wizard completes itself on the first event.
  useEffect(() => {
    const es = new EventSource(`/live/events?tenant_id=${tenantId}`);
    es.onmessage = () => setGotEvent(true);
    return () => es.close();
  }, [tenantId]);

  const origin = typeof window === "undefined" ? "" : window.location.origin;
  const snippet = apiKey
    ? `<script src="${origin}/cdp.js"></script>
<script>
  cdp.init({ apiKey: "${apiKey}", endpoint: "${origin}" });
  cdp.track("page_viewed", { path: location.pathname });
</script>`
    : "";
  const curl = apiKey
    ? `curl -X POST ${origin || "http://localhost:8080"}/cdp.ingest.v1.IngestService/Track \\
  -H 'content-type: application/json' \\
  -H 'authorization: Bearer ${apiKey}' \\
  -d '{"event":{"name":"first_event","userId":"user-1"}}'`
    : "";

  return (
    <Card
      title="Get your first event flowing"
      actions={
        <button onClick={onDone} className="text-xs text-stone-400 hover:text-stone-600">
          skip for now
        </button>
      }
    >
      <ol className="space-y-5">
        <li>
          <StepLabel n={1} done={Boolean(apiKey)} label="Grab your API key" />
          {apiKey ? (
            <div className="mt-2 rounded-lg border border-amber-300 bg-amber-50 p-3">
              <p className="text-xs font-medium text-amber-800">
                Copy this key now — it is shown only once.
              </p>
              <code className="mt-1.5 block break-all rounded bg-white px-2 py-1.5 text-xs text-stone-800">
                {apiKey}
              </code>
            </div>
          ) : (
            <div className="mt-2">
              <Button
                variant="secondary"
                disabled={!sourceId || createKey.isPending}
                onClick={() =>
                  createKey.mutate(sourceId!, {
                    onSuccess: (r) => setApiKey(r.apiKey?.secret ?? null),
                  })
                }
              >
                {createKey.isPending ? "Minting…" : "Mint an API key"}
              </Button>
            </div>
          )}
        </li>
        <li>
          <StepLabel n={2} done={gotEvent} label="Send an event" />
          {apiKey && (
            <div className="mt-2 grid gap-2 lg:grid-cols-2">
              <div>
                <p className="mb-1 text-xs text-stone-500">In your website:</p>
                <pre className="overflow-x-auto rounded-lg bg-stone-900 p-3 text-xs leading-relaxed text-stone-100">
                  {snippet}
                </pre>
              </div>
              <div>
                <p className="mb-1 text-xs text-stone-500">Or from a terminal:</p>
                <pre className="overflow-x-auto rounded-lg bg-stone-900 p-3 text-xs leading-relaxed text-stone-100">
                  {curl}
                </pre>
              </div>
            </div>
          )}
        </li>
        <li>
          <StepLabel n={3} done={gotEvent} label="Watch it arrive" />
          <div className="mt-2 flex items-center gap-2.5">
            {gotEvent ? (
              <>
                <Badge className="bg-green-50 text-green-700">event received 🎉</Badge>
                <span className="text-sm text-stone-600">
                  Your pipeline is live — profiles and segments build from here.
                </span>
                <Button onClick={onDone}>Open my workspace</Button>
              </>
            ) : (
              <>
                <span className="h-2 w-2 animate-pulse rounded-full bg-[#c96442]" />
                <span className="text-sm text-stone-500">waiting for your first event…</span>
              </>
            )}
          </div>
        </li>
      </ol>
    </Card>
  );
}

function StepLabel({ n, done, label }: { n: number; done: boolean; label: string }) {
  return (
    <div className="flex items-center gap-2">
      <span
        className={`flex h-5 w-5 items-center justify-center rounded-full text-xs font-semibold ${
          done ? "bg-green-100 text-green-700" : "bg-[#f3e6df] text-[#b5563a]"
        }`}
      >
        {done ? "✓" : n}
      </span>
      <span className="text-sm font-medium text-stone-800">{label}</span>
    </div>
  );
}
