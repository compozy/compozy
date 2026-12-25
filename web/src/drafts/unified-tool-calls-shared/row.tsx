import { Clock3, ShieldOff } from "@compozy/ui/icons";
import { useId, useState } from "react";

import { Pill, ToolCallStatusIcon, TranscriptDisclosure, cn } from "@compozy/ui";

import {
  attachedApprovals,
  codeLines,
  commandPreview,
  hasDetails,
  lineRange,
  toolFamily,
  verbFor,
} from "./details";
import { UnifiedToolInspector, type InspectorProps } from "./inspector";
import { ToolIcon } from "./tool-icon";
import { DiffStat, ToolTarget } from "./tool-target";
import { chipClass, disclosureLine, panelAxis, rowAxis } from "./transcript-layout";
import type { PermissionFixture, ToolFixture } from "./types";
import { countLabel, useTranscriptCopy, type TranscriptCopy } from "./use-transcript-copy";

const emptyPermissions: readonly PermissionFixture[] = [];

export interface RowProps extends InspectorProps {
  defaultExpanded?: boolean;
  onRail?: boolean;
}

function summaryFor(call: ToolFixture, t: TranscriptCopy) {
  const { input, items, matches, tools, steps, todos, durationMs, httpStatus } = call;
  switch (toolFamily(call)) {
    case "read":
      return lineRange(call);
    case "write":
      if (typeof input?.content === "string" && call.outcome === "completed") {
        return "+" + countLabel(t, "lines", input.content ? codeLines(input.content).length : 0);
      }
      break;
    case "delete":
      if (call.outcome === "completed" && !input?.recursive) return t.fileOnly;
      break;
    case "search":
      if (matches) {
        const hits = matches.reduce((total, file) => total + file.lines.length, 0);
        return [countLabel(t, "matches", hits), countLabel(t, "files", matches.length)].join(" · ");
      }
      break;
    case "list":
      return items && countLabel(t, "items", items.length);
    case "toolSearch":
      return tools && countLabel(t, "found", tools.length);
    case "subagent":
    case "swarm":
      if (steps) {
        const failed = steps.filter(step => step.outcome === "failed").length;
        const count = countLabel(t, "steps", steps.length);
        return failed ? count + " · " + countLabel(t, "failed", failed) : count;
      }
      break;
    case "todo":
      return todos && t.progress(todos.filter(item => item.status === "done").length, todos.length);
    case "worktree":
      if (typeof input?.base_ref === "string") return `${t.fromBase} ${input.base_ref}`;
      break;
    case "monitor":
      if (input?.kind === "pull_request") return t.checksAndReviews;
      break;
    case "fetch":
    case "browser":
      if (httpStatus !== undefined) return `HTTP ${httpStatus}`;
      break;
  }
  return durationMs !== undefined ? t.duration(durationMs) : undefined;
}

function RowOutcome({ call, t }: { call: ToolFixture; t: TranscriptCopy }) {
  const { outcome, exitCode, absorbed } = call;
  switch (outcome) {
    case "completed":
      return null;
    case "running":
      return <ToolCallStatusIcon status="running" />;
    case "failed":
      return (
        <span className="flex shrink-0 items-center gap-1.5">
          {exitCode !== undefined ? (
            <Pill mono size="xs" tone={absorbed ? "neutral" : "destructive"} className={chipClass}>
              {t.exit} {exitCode}
            </Pill>
          ) : null}
          <ToolCallStatusIcon status={absorbed ? "absorbed" : "failed"} />
          {absorbed ? (
            <span className="text-transcript-caption text-subtle">({t.retried})</span>
          ) : null}
        </span>
      );
    case "timed_out":
      return (
        <Pill tone="warning" size="xs" className={chipClass}>
          <Clock3 aria-hidden="true" />
          {t.timed_out}
        </Pill>
      );
    case "declined":
      return (
        <Pill size="xs" className={chipClass}>
          <ShieldOff aria-hidden="true" />
          {t.declined}
        </Pill>
      );
    case "canceled":
      return <span className="text-transcript-meta text-subtle">{t.canceled}</span>;
  }
}

function RowLabel({
  call,
  t,
  verb,
  summary,
}: {
  call: ToolFixture;
  t: TranscriptCopy;
  verb: string;
  summary?: string;
}) {
  const family = toolFamily(call);
  const keepStats = [
    "read",
    "edit",
    "write",
    "move",
    "delete",
    "list",
    "terminal",
    "execute",
  ].includes(family);
  return (
    <span
      className={cn(
        "flex min-w-0 items-center gap-x-1.5 gap-y-1 tabular-nums",
        !keepStats && "flex-wrap"
      )}
    >
      <span className="max-w-full shrink-0 font-medium wrap-anywhere text-fg-2">{verb}</span>
      <ToolTarget call={call} t={t} />
      {call.diff ? <DiffStat diff={call.diff} t={t} /> : null}
      {summary ? (
        <span
          className={cn(
            "max-w-full shrink-0 text-transcript-meta text-muted-foreground",
            family === "read" && "font-mono text-transcript-caption",
            family === "write" && "text-success",
            call.durationMs !== undefined && "hidden text-transcript-caption text-faint sm:inline"
          )}
        >
          {call.durationMs !== undefined || family === "monitor" ? "· " : null}
          {summary}
        </span>
      ) : null}
      {call.server ? (
        <Pill size="xs" mono className={cn(chipClass, "text-muted-foreground")}>
          <span className="truncate" title={call.server}>
            {call.server}
          </span>
        </Pill>
      ) : call.origin ? (
        <span className="text-transcript-meta text-subtle">{call.origin}</span>
      ) : null}
    </span>
  );
}

function rowStatus(call: ToolFixture) {
  return call.outcome === "failed" && call.absorbed ? "absorbed" : call.outcome;
}

function rowAriaLabel(
  call: ToolFixture,
  family: ReturnType<typeof toolFamily>,
  verb: string,
  summary: string | undefined,
  status: ReturnType<typeof rowStatus>,
  t: TranscriptCopy
) {
  const target = family === "execute" || family === "terminal" ? commandPreview(call) : call.target;
  return [
    verb,
    target,
    call.scope,
    summary,
    call.server ?? call.origin,
    call.diff && t.diff(call.diff.added, call.diff.removed),
    call.outcome === "failed" && call.exitCode !== undefined && `${t.exit} ${call.exitCode}`,
    t[status],
  ]
    .filter(Boolean)
    .join(" · ");
}

export function UnifiedToolRow({
  call,
  permissions = emptyPermissions,
  defaultExpanded = false,
  onRail = false,
}: RowProps) {
  const t = useTranscriptCopy();
  const [open, setOpen] = useState(defaultExpanded);
  const id = useId();
  const expandable = hasDetails(call, attachedApprovals(call, permissions));
  const status = rowStatus(call);
  const family = toolFamily(call);
  const verb = verbFor(call, t);
  const summary = summaryFor(call, t);
  const label = rowAriaLabel(call, family, verb, summary, status, t);
  const icon = <ToolIcon family={family} server={call.server} toolName={call.toolName} />;
  const content = <RowLabel call={call} t={t} verb={verb} summary={summary} />;
  const outcome =
    call.outcome === "completed" ? null : (
      <span className="mt-px inline-flex shrink-0 items-center">
        <RowOutcome call={call} t={t} />
      </span>
    );
  const height = onRail
    ? "min-h-[26px] py-0.5 [&_[data-slot=transcript-disclosure-chevron]]:top-3"
    : "min-h-7 py-1";
  const bodyClass = call.steps?.length ? "min-w-0" : panelAxis;

  return (
    <div
      data-slot="tool-call-row"
      data-call-id={call.id}
      data-outcome={call.outcome}
      data-status={status}
      data-expanded={expandable ? open : undefined}
      className="relative min-w-0"
    >
      {expandable ? (
        <TranscriptDisclosure
          data-slot="tool-call-row-trigger"
          aria-label={label}
          aria-controls={open ? id : undefined}
          className={cn(disclosureLine, height)}
          expanded={open}
          onToggle={() => setOpen(!open)}
          icon={icon}
          label={content}
          trailing={outcome}
        />
      ) : (
        <div
          role="group"
          data-slot="tool-call-row-static"
          aria-label={label}
          className={cn(rowAxis, height, "pr-5")}
        >
          {icon}
          <span className="min-w-0 flex-1">{content}</span>
          {outcome}
        </div>
      )}
      {expandable && open ? (
        <div id={id} data-slot="tool-call-row-body" className={bodyClass}>
          <UnifiedToolInspector call={call} permissions={permissions} />
        </div>
      ) : null}
    </div>
  );
}
