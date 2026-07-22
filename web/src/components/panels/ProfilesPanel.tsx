"use client";

import { useEffect, useState } from "react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { ExternalLink, Search, Users } from "lucide-react";
import { Badge, Button, Card, EmptyState, Input, SkeletonRows } from "@/components/ui";
import { type Profile } from "@/gen/cdp/admin/v1/admin_pb";
import { PROFILES_PAGE_SIZE, useProfile, useProfiles } from "@/lib/api";

export function ProfilesPanel({ tenantId }: { tenantId: string }) {
  const [offset, setOffset] = useState(0);
  const [openUserId, setOpenUserId] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  // Server-side search: a tenant can hold millions of profiles, so filtering
  // has to happen in Postgres, not in the browser. Debounced to keep it to one
  // query per pause rather than per keystroke.
  useEffect(() => {
    const t = setTimeout(() => {
      setSearch(query.trim());
      setOffset(0);
    }, 350);
    return () => clearTimeout(t);
  }, [query]);
  const profiles = useProfiles(tenantId, offset, search);
  const total = Number(profiles.data?.total ?? 0n);

  return (
    <Card
      title="Profiles"
      actions={
        <div className="flex items-center gap-3">
          {total > 0 && (
            <span className="hidden text-xs tabular-nums text-ink-3 sm:inline">
              {offset + 1}–{Math.min(offset + PROFILES_PAGE_SIZE, total)} of{" "}
              {total.toLocaleString()}
            </span>
          )}
          <div className="relative w-56">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-4"
              strokeWidth={2}
            />
            <Input
              className="!py-1.5 pl-8 text-xs"
              placeholder="Search id, email, any trait"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
          </div>
        </div>
      }
    >
      {profiles.isLoading && <SkeletonRows rows={4} />}
      {profiles.data?.profiles.length === 0 &&
        (search ? (
          <EmptyState icon={Search} title="No matches">
            No profile matches “{search}”. Search covers the user id and every trait value.
          </EmptyState>
        ) : (
          <EmptyState icon={Users} title="No profiles yet">
            Profiles appear when events carry a user id (identify or track).
          </EmptyState>
        ))}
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
      <div
        role="button"
        tabIndex={0}
        onClick={onToggle}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            onToggle();
          }
        }}
        className="w-full cursor-pointer p-3.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-brand/25"
      >
        <div className="flex items-center justify-between gap-3">
          <div className="flex min-w-0 items-center gap-2.5">
            <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-brand-tint text-xs font-semibold text-brand-hover">
              {profile.userId.slice(0, 2).toUpperCase()}
            </span>
            {/* Opens the full customer page in a new tab, so the operator keeps
                their place in the list. */}
            <a
              href={`/u/${tenantId}/${encodeURIComponent(profile.userId)}`}
              target="_blank"
              rel="noopener noreferrer"
              onClick={(e) => e.stopPropagation()}
              className="group inline-flex min-w-0 items-center gap-1.5 font-medium text-ink outline-none hover:text-brand-hover"
            >
              <span className="truncate">{profile.userId}</span>
              <ExternalLink
                className="h-3 w-3 shrink-0 text-ink-4 transition group-hover:text-brand-hover"
                strokeWidth={2}
              />
            </a>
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
      </div>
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

