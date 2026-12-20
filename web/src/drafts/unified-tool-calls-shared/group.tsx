import { Layers } from "@compozy/ui/icons";
import { useId, useState } from "react";

import { Spinner, TranscriptDisclosure } from "@compozy/ui";

import { countLabel, useTranscriptCopy } from "./use-transcript-copy";
import { isAutomaticApproval, matchesCall } from "./details";
import { PermissionReceipt, TurnPermissionsAudit } from "./permissions";
import { UnifiedToolRow } from "./row";
import type { PermissionFixture, ToolCategory, ToolFixture, WorkEntry } from "./types";

function internalRead(call: ToolFixture) {
  return call.visibility === "internal" && call.category === "read" && call.outcome === "completed";
}

export function InternalReadsDisclosure({
  calls,
  permissions,
  defaultExpanded = false,
}: {
  calls: readonly ToolFixture[];
  permissions?: readonly PermissionFixture[];
  defaultExpanded?: boolean;
}) {
  const [open, setOpen] = useState(defaultExpanded);
  const t = useTranscriptCopy();
  const id = useId();
  const reads = calls.filter(internalRead);
  if (!reads.length) return null;
  return (
    <div className="min-w-0">
      <TranscriptDisclosure
        variant="turn"
        className="text-transcript-meta"
        expanded={open}
        icon={null}
        label={countLabel(t, "internal", reads.length)}
        onToggle={() => setOpen(!open)}
        aria-controls={open ? id : undefined}
      />
      {open ? (
        <div id={id} className="session-fold-body session-rail">
          {reads.map(call => (
            <UnifiedToolRow key={call.id} call={call} permissions={permissions} onRail />
          ))}
        </div>
      ) : null}
    </div>
  );
}

const categories: readonly ToolCategory[] = [
  "read",
  "write",
  "edit",
  "move",
  "delete",
  "execute",
  "search",
  "fetch",
  "mcp",
  "other",
];

function categoryCount(calls: readonly ToolFixture[], category: ToolCategory) {
  const rows = calls.filter(call => call.category === category);
  if (category === "read" || category === "edit" || category === "write") {
    return new Set(rows.map(call => call.target ?? call.id)).size;
  }
  return rows.length;
}

export interface WorkGroupProps {
  entries: readonly WorkEntry[];
  permissions?: readonly PermissionFixture[];
  defaultExpanded?: boolean;
  defaultInternalExpanded?: boolean;
  defaultAuditExpanded?: boolean;
  expandedCallId?: string;
  summary?: "semantic" | "counts";
  activity?: "running" | "thinking" | "canceled";
}

function buildWorkGroupSummary(
  entries: readonly WorkEntry[],
  calls: readonly ToolFixture[],
  visible: readonly ToolFixture[],
  active: WorkGroupProps["activity"],
  summary: "semantic" | "counts",
  t: ReturnType<typeof useTranscriptCopy>
) {
  const parts: string[] = [];
  function add(key: keyof typeof t.counts, n: number) {
    if (n) parts.push(countLabel(t, key, n));
  }
  if (active) parts.push(t[active]);
  if (summary === "counts") {
    add("tools", visible.length);
  } else {
    for (const category of categories) add(category, categoryCount(visible, category));
  }
  add("thoughts", entries.length - calls.length);
  for (const outcome of ["failed", "declined", "timed_out", "canceled"] as const) {
    add(outcome, visible.filter(call => call.outcome === outcome).length);
  }
  const hidden = calls.length - visible.length;
  if (summary === "counts" || !parts.length) add("internal", hidden);
  return { label: parts.join(" · "), hidden };
}

function WorkGroupStep({
  entry,
  automatic,
  expandedCallId,
}: {
  entry: WorkEntry;
  automatic: readonly PermissionFixture[];
  expandedCallId?: string;
}) {
  if ("thought" in entry) {
    return (
      <div className="session-rail-step">
        <p className="px-1 py-1 text-transcript-body leading-prose wrap-anywhere text-subtle">
          {entry.thought}
        </p>
      </div>
    );
  }
  if (internalRead(entry)) return null;
  return (
    <div className="session-rail-step">
      <UnifiedToolRow
        call={entry}
        onRail
        permissions={automatic}
        defaultExpanded={entry.id === expandedCallId}
      />
    </div>
  );
}

export function UnifiedWorkGroup({
  entries,
  permissions = [],
  defaultExpanded = false,
  defaultInternalExpanded,
  defaultAuditExpanded,
  expandedCallId,
  summary = "semantic",
  activity,
}: WorkGroupProps) {
  const t = useTranscriptCopy();
  const id = useId();
  const [open, setOpen] = useState(defaultExpanded);
  const calls = entries.filter((entry): entry is ToolFixture => !("thought" in entry));
  const visible = calls.filter(call => !internalRead(call));
  const active =
    activity ?? (visible.some(call => call.outcome === "running") ? "running" : undefined);
  const live = active === "running" || active === "thinking";
  const { label, hidden } = buildWorkGroupSummary(entries, calls, visible, active, summary, t);
  const automatic = permissions.filter(isAutomaticApproval);
  const unmatched = automatic.filter(item => !calls.some(call => matchesCall(item, call.id)));
  const receipts = permissions.filter(item => !isAutomaticApproval(item));

  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      {entries.length ? (
        <TranscriptDisclosure
          icon={<Layers className="size-3.5" aria-hidden="true" />}
          expanded={open}
          aria-controls={open ? id : undefined}
          className="tabular-nums [&>span:last-child]:whitespace-normal"
          label={label}
          trailing={live ? <Spinner className="size-3 shrink-0" aria-hidden="true" /> : undefined}
          onToggle={() => setOpen(!open)}
        />
      ) : null}
      {open && entries.length ? (
        <div id={id} className="session-rail min-w-0">
          {entries.map(entry => (
            <WorkGroupStep
              key={entry.id}
              entry={entry}
              automatic={automatic}
              expandedCallId={expandedCallId}
            />
          ))}
          {hidden ? (
            <div className="session-rail-step">
              <InternalReadsDisclosure
                calls={calls}
                permissions={automatic}
                defaultExpanded={defaultInternalExpanded}
              />
            </div>
          ) : null}
        </div>
      ) : null}
      {receipts.map(permission => (
        <PermissionReceipt key={permission.id} permission={permission} />
      ))}
      <TurnPermissionsAudit permissions={unmatched} defaultExpanded={defaultAuditExpanded} />
    </div>
  );
}
