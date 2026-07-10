"use client";

import { useState } from "react";
import { Badge, Button, Card, Input, SkeletonRows, Spinner, useToast } from "@/components/ui";
import { type Source, type Tenant } from "@/gen/cdp/admin/v1/admin_pb";
import { useCreateApiKey, useCreateSource, useSources } from "@/lib/api";

export function SourcesPanel({ tenant }: { tenant: Tenant }) {
  const sources = useSources(tenant.id);
  const createSource = useCreateSource(tenant.id);
  const [name, setName] = useState("");
  const [kind, setKind] = useState("web");

  return (
    <Card title={`Sources · ${tenant.name}`}>
      {sources.isLoading && <SkeletonRows rows={2} />}
      <ul className="space-y-2.5">
        {sources.data?.sources.length === 0 && (
          <li className="rounded-lg border border-dashed border-line p-4 text-center text-sm text-ink-3">
            No sources yet — add one below to start ingesting.
          </li>
        )}
        {sources.data?.sources.map((s) => <SourceRow key={s.id} source={s} />)}
      </ul>

      <form
        className="mt-4 flex flex-wrap gap-2 border-t border-line-2 pt-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (!name.trim()) return;
          createSource.mutate({ name: name.trim(), kind }, { onSuccess: () => setName("") });
        }}
      >
        <Input
          className="flex-1"
          placeholder="Source name"
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <select
          value={kind}
          onChange={(e) => setKind(e.target.value)}
          className="rounded-lg border border-line-3 bg-surface px-3 py-2 text-sm outline-none focus:border-brand focus:ring-2 focus:ring-brand/20"
        >
          <option value="web">web</option>
          <option value="ios">ios</option>
          <option value="android">android</option>
          <option value="server">server</option>
        </select>
        <Button type="submit" variant="secondary" disabled={createSource.isPending}>
          Add source
        </Button>
      </form>
    </Card>
  );
}

function SourceRow({ source }: { source: Source }) {
  const createKey = useCreateApiKey();
  const toast = useToast();
  const [secret, setSecret] = useState<string | null>(null);

  return (
    <li className="rounded-lg border border-line p-3.5">
      <div className="flex items-center justify-between gap-3">
        <div className="flex items-center gap-2.5">
          <span className="font-medium text-ink">{source.name}</span>
          <Badge className="bg-surface-2 text-ink-2 font-mono">{source.kind}</Badge>
        </div>
        <Button
          variant="secondary"
          onClick={() =>
            createKey.mutate(source.id, {
              onSuccess: (r) => {
                setSecret(r.apiKey?.secret ?? "");
                toast.push("API key minted");
              },
              onError: (e) => toast.push(String(e), "error"),
            })
          }
          disabled={createKey.isPending}
        >
          {createKey.isPending ? <Spinner /> : "New API key"}
        </Button>
      </div>
      {secret && (
        <div className="mt-3 rounded-lg border border-warn-line bg-warn-bg p-3">
          <p className="text-xs font-medium text-warn-fg">
            Copy this key now — it is shown only once.
          </p>
          <code className="mt-1.5 block break-all rounded bg-surface px-2 py-1.5 font-mono text-xs text-ink">
            {secret}
          </code>
        </div>
      )}
    </li>
  );
}

