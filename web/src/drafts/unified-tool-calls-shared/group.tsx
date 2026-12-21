import { Brain, FolderLock, Layers } from "@compozy/ui/icons";
import { useId, useState } from "react";

import { Spinner, TranscriptDisclosure, cn } from "@compozy/ui";

import { isAutomaticApproval, toolFamily } from "./details";
import { PermissionReceipt, TurnPermissionsAudit } from "./permissions";
import { UnifiedToolRow } from "./row";
import { ToolIcon } from "./tool-icon";
import { disclosureLine, iconWell, rail, railStep, rowAxis } from "./transcript-layout";
import type { PermissionFixture, ToolCategory, ToolFixture, WorkEntry } from "./types";
import { countLabel, useTranscriptCopy, type TranscriptCopy } from "./use-transcript-copy";

function internalRead(call: ToolFixture) {
  return call.visibility === "internal" && call.category === "read" && call.outcome === "completed";
}

// A hosted approval can identify both the gateway call and the provider call.
// Prefer the gateway row if both IDs occur in this turn.
function permissionOwner(permission: PermissionFixture, calls: readonly ToolFixture[]) {
  return (
    calls.find(call => call.id === permission.tool_call_id) ??
    calls.find(call => call.id === permission.provider_tool_call_id)
  );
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
    <div className="relative min-w-0">
      <TranscriptDisclosure
        className={cn(disclosureLine, "min-h-6 py-0.5 text-transcript-meta tabular-nums")}
        expanded={open}
        icon={
          <span className={cn(iconWell, "bg-surface-2 text-subtle")}>
            <FolderLock className="size-3" aria-hidden="true" />
          </span>
        }
        label={countLabel(t, "internal", reads.length)}
        onToggle={() => setOpen(!open)}
        aria-controls={open ? id : undefined}
      />
      {open ? (
        <div id={id} className={rail}>
          {reads.map(call => (
            <div key={call.id} className={railStep}>
              <UnifiedToolRow
                call={call}
                permissions={permissions?.filter(item => permissionOwner(item, reads) === call)}
                onRail
              />
            </div>
          ))}
        </div>
      ) : null}
    </div>
  );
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

interface SummaryPart {
  key: string;
  label: string;
  tone?: string;
}

function summarize(
  visible: readonly ToolFixture[],
  thoughts: number,
  hidden: number,
  active: WorkGroupProps["activity"],
  mode: WorkGroupProps["summary"],
  t: TranscriptCopy
) {
  const parts: SummaryPart[] = [];
  function add(key: keyof TranscriptCopy["counts"], n: number, tone?: string) {
    if (n) parts.push({ key, label: countLabel(t, key, n), tone });
  }
  if (active) parts.push({ key: "activity", label: t[active], tone: "text-fg" });
  if (mode === "counts") {
    add("tools", visible.length);
  } else {
    // Keep shell and MCP totals across their specialized row treatments.
    const byCategory = new Map<ToolCategory, Set<string>>();
    for (const { category, target, id } of visible) {
      const keys = byCategory.get(category) ?? new Set<string>();
      keys.add(["read", "write", "edit"].includes(category) ? (target ?? id) : id);
      byCategory.set(category, keys);
    }
    for (const category of ["read", "write", "edit", "execute", "mcp"] as const) {
      add(category, byCategory.get(category)?.size ?? 0);
      byCategory.delete(category);
    }
    for (const [key, items] of byCategory) add(key, items.size);
  }
  add("thoughts", thoughts, "text-subtle font-normal");
  const tones = {
    failed: "text-destructive",
    declined: "text-fg-2",
    timed_out: "text-warning",
    canceled: "text-subtle",
  };
  for (const outcome of ["failed", "declined", "timed_out", "canceled"] as const) {
    add(outcome, visible.filter(call => call.outcome === outcome).length, tones[outcome]);
  }
  if (mode === "counts" || !parts.length) add("internal", hidden, "text-subtle");
  return parts;
}

function SummaryLabel({ parts }: { parts: SummaryPart[] }) {
  return (
    <span className="flex flex-wrap items-center gap-x-4 gap-y-0.5 overflow-hidden font-medium text-fg-2 tabular-nums">
      {parts.map(({ key, label, tone }) => (
        <span key={key} className={cn("relative inline-flex items-center", tone)}>
          <span
            aria-hidden="true"
            className="absolute -left-2 -translate-x-1/2 text-transcript-caption text-faint"
          >
            ·
          </span>
          {label}
        </span>
      ))}
    </span>
  );
}

function GroupIcon({ calls }: { calls: readonly ToolFixture[] }) {
  const first = calls[0];
  if (first && calls.every(call => toolFamily(call) === toolFamily(first))) {
    const sameServer = calls.every(call => call.server === first.server);
    return (
      <ToolIcon
        family={toolFamily(first)}
        server={sameServer ? first.server : undefined}
        toolName={first.toolName}
      />
    );
  }
  const Icon = calls.length ? Layers : Brain;
  return (
    <span className={cn(iconWell, "bg-surface-2 text-fg-2")}>
      <Icon className="size-3.5" aria-hidden="true" />
    </span>
  );
}

const emptyPermissions: readonly PermissionFixture[] = [];

function Thought({ text }: { text: string }) {
  return (
    <div className={cn(rowAxis, "relative items-start py-0.5")}>
      <span className={cn(iconWell, "bg-canvas text-faint")}>
        <Brain className="size-3" aria-hidden="true" />
      </span>
      <p className="min-w-0 text-transcript-body leading-5 wrap-anywhere text-subtle">{text}</p>
    </div>
  );
}

function partitionGroupPermissions(
  permissions: readonly PermissionFixture[],
  calls: readonly ToolFixture[],
  visible: readonly ToolFixture[],
  open: boolean
) {
  const automaticByOwner = new Map<ToolFixture, PermissionFixture[]>();
  const internalPermissions: PermissionFixture[] = [];
  const unmatched: PermissionFixture[] = [];
  const receipts: Array<{ permission: PermissionFixture; owner?: ToolFixture }> = [];
  for (const permission of permissions) {
    if (isAutomaticApproval(permission)) {
      const owner = permissionOwner(permission, calls);
      if (!owner) {
        unmatched.push(permission);
      } else {
        const list = automaticByOwner.get(owner);
        if (list) list.push(permission);
        else automaticByOwner.set(owner, [permission]);
        if (internalRead(owner)) internalPermissions.push(permission);
      }
    } else {
      receipts.push({
        permission,
        owner: open ? permissionOwner(permission, visible) : undefined,
      });
    }
  }
  return { automaticByOwner, internalPermissions, unmatched, receipts };
}

function WorkGroupRail({
  id,
  entries,
  calls,
  hidden,
  automaticByOwner,
  internalPermissions,
  receipts,
  expandedCallId,
  defaultInternalExpanded,
}: {
  id: string;
  entries: readonly WorkEntry[];
  calls: readonly ToolFixture[];
  hidden: number;
  automaticByOwner: Map<ToolFixture, PermissionFixture[]>;
  internalPermissions: readonly PermissionFixture[];
  receipts: readonly { permission: PermissionFixture; owner?: ToolFixture }[];
  expandedCallId?: string;
  defaultInternalExpanded?: boolean;
}) {
  return (
    <div id={id} className={rail}>
      {entries.map(entry => {
        if ("thought" in entry) {
          return (
            <div key={entry.id} className={railStep}>
              <Thought text={entry.thought} />
            </div>
          );
        }
        if (internalRead(entry)) return null;
        return (
          <div key={entry.id} className={railStep}>
            <UnifiedToolRow
              call={entry}
              onRail
              permissions={automaticByOwner.get(entry)}
              defaultExpanded={entry.id === expandedCallId}
            />
            {receipts.map(({ permission, owner }) =>
              owner === entry ? (
                <PermissionReceipt key={permission.id} permission={permission} paired />
              ) : null
            )}
          </div>
        );
      })}
      {hidden ? (
        <div className={railStep}>
          <InternalReadsDisclosure
            calls={calls}
            permissions={internalPermissions}
            defaultExpanded={defaultInternalExpanded}
          />
        </div>
      ) : null}
    </div>
  );
}

export function UnifiedWorkGroup({
  entries,
  permissions = emptyPermissions,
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
  const hidden = calls.length - visible.length;
  const parts = summarize(visible, entries.length - calls.length, hidden, active, summary, t);
  const { automaticByOwner, internalPermissions, unmatched, receipts } = partitionGroupPermissions(
    permissions,
    calls,
    visible,
    open
  );

  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      {entries.length ? (
        <TranscriptDisclosure
          icon={<GroupIcon calls={visible.length ? visible : calls} />}
          expanded={open}
          aria-label={parts.map(part => part.label).join(" · ")}
          aria-controls={open ? id : undefined}
          className={disclosureLine}
          label={<SummaryLabel parts={parts} />}
          trailing={live ? <Spinner className="size-3 shrink-0" aria-hidden="true" /> : undefined}
          onToggle={() => setOpen(!open)}
        />
      ) : null}
      {open && entries.length ? (
        <WorkGroupRail
          id={id}
          entries={entries}
          calls={calls}
          hidden={hidden}
          automaticByOwner={automaticByOwner}
          internalPermissions={internalPermissions}
          receipts={receipts}
          expandedCallId={expandedCallId}
          defaultInternalExpanded={defaultInternalExpanded}
        />
      ) : null}
      {receipts.map(({ permission, owner }) =>
        owner ? null : <PermissionReceipt key={permission.id} permission={permission} standalone />
      )}
      <TurnPermissionsAudit permissions={unmatched} defaultExpanded={defaultAuditExpanded} />
    </div>
  );
}
