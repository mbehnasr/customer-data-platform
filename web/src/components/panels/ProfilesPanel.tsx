"use client";

import { useState } from "react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Badge, Button, Card, SkeletonRows } from "@/components/ui";
import { type Profile } from "@/gen/cdp/admin/v1/admin_pb";
import { PROFILES_PAGE_SIZE, useProfile, useProfiles } from "@/lib/api";

export function ProfilesPanel({ tenantId }: { tenantId: string }) {
  const [offset, setOffset] = useState(0);
  const [openUserId, setOpenUserId] = useState<string | null>(null);
  const profiles = useProfiles(tenantId, offset);
  const total = Number(profiles.data?.total ?? 0n);

  return (
    <Card
      title="Profiles"
      actions={
        total > 0 ? (
          <span className="text-xs text-ink-3">
            {offset + 1}–{Math.min(offset + PROFILES_PAGE_SIZE, total)} of {total}
          </span>
        ) : undefined
      }
    >
      {profiles.isLoading && <SkeletonRows rows={4} />}
      {profiles.data?.profiles.length === 0 && (
        <p className="rounded-lg border border-dashed border-line p-4 text-center text-sm text-ink-3">
          No profiles yet — they appear when events carry a user id (identify or track).
        </p>
      )}
      <ul className="space-y-2.5">
        {profiles.data?.profiles.map((p) => (
          <ProfileRow
            key={p.id}
            profile={p}
            tenantId={tenantId}
            open={openUserId === p.userId}
            onToggle={() => setOpenUserId(openUserId === p.userId ? null : p.userId)}
          />
        ))}
      </ul>
      {total > PROFILES_PAGE_SIZE && (
        <div className="mt-4 flex items-center justify-end gap-2 border-t border-line-2 pt-4">
          <Button
            variant="secondary"
            disabled={offset === 0}
            onClick={() => setOffset(Math.max(0, offset - PROFILES_PAGE_SIZE))}
          >
            Previous
          </Button>
          <Button
            variant="secondary"
            disabled={offset + PROFILES_PAGE_SIZE >= total}
            onClick={() => setOffset(offset + PROFILES_PAGE_SIZE)}
          >
            Next
          </Button>
        </div>
      )}
    </Card>
  );
}

function ProfileRow({
  profile,
  tenantId,
  open,
  onToggle,
}: {
  profile: Profile;
  tenantId: string;
  open: boolean;
  onToggle: () => void;
}) {
  const detail = useProfile(tenantId, open ? profile.userId : null);
  const traits = parseTraits(profile.traitsJson);
  const lastSeen = profile.lastSeen ? timestampDate(profile.lastSeen).toLocaleString() : "—";

  return (
    <li className="rounded-lg border border-line">
      <button onClick={onToggle} className="w-full p-3.5 text-left outline-none">
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <span className="flex h-7 w-7 items-center justify-center rounded-full bg-brand-tint text-xs font-semibold text-brand-hover">
              {profile.userId.slice(0, 2).toUpperCase()}
            </span>
            <span className="font-medium text-ink">{profile.userId}</span>
          </div>
          <div className="flex items-center gap-2.5 text-xs text-ink-3">
            <Badge className="bg-surface-2 text-ink-2">
              {profile.eventCount.toString()} events
            </Badge>
            <span>last seen {lastSeen}</span>
          </div>
        </div>
        {Object.keys(traits).length > 0 && (
          <div className="mt-2.5 flex flex-wrap gap-1.5">
            {Object.entries(traits).map(([k, v]) => (
              <span key={k} className="rounded-md bg-surface-2 px-2 py-0.5 text-xs text-ink-2">
                {k}
                <span className="text-ink-4"> : {formatTrait(v)}</span>
              </span>
            ))}
          </div>
        )}
      </button>
      {open && (
        <div className="border-t border-line-2 px-3.5 py-3">
          {detail.isLoading && <p className="text-sm text-ink-4">Loading…</p>}
          {detail.data?.profile && (
            <dl className="space-y-1.5 text-xs">
              <div className="flex gap-2">
                <dt className="w-28 shrink-0 font-medium text-ink-3">Linked anon ids</dt>
                <dd className="flex flex-wrap gap-1.5">
                  {detail.data.profile.anonymousIds.length === 0 && (
                    <span className="text-ink-4">none</span>
                  )}
                  {detail.data.profile.anonymousIds.map((a) => (
                    <code key={a} className="rounded bg-surface-2 px-1.5 py-0.5 text-ink-2">
                      {a}
                    </code>
                  ))}
                </dd>
              </div>
              <div className="flex gap-2">
                <dt className="w-28 shrink-0 font-medium text-ink-3">First seen</dt>
                <dd className="text-ink-2">
                  {detail.data.profile.firstSeen
                    ? timestampDate(detail.data.profile.firstSeen).toLocaleString()
                    : "—"}
                </dd>
              </div>
              <div className="flex gap-2">
                <dt className="w-28 shrink-0 font-medium text-ink-3">Profile id</dt>
                <dd>
                  <code className="rounded bg-surface-2 px-1.5 py-0.5 text-ink-2">
                    {detail.data.profile.id}
                  </code>
                </dd>
              </div>
            </dl>
          )}
        </div>
      )}
    </li>
  );
}

function parseTraits(json: string): Record<string, unknown> {
  try {
    const parsed: unknown = JSON.parse(json);
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
  } catch {
    // fall through: malformed traits render as no chips
  }
  return {};
}

function formatTrait(v: unknown): string {
  if (typeof v === "string") return v;
  return JSON.stringify(v) ?? String(v);
}

