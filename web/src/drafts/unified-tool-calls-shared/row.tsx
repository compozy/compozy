import { useLocale } from "@compozy/i18n/react";
import {
  ArrowRightLeft,
  FilePenLine,
  FilePlus2,
  FileText,
  FolderOpen,
  Globe,
  Plug,
  Search,
  Terminal,
  Trash2,
  Wrench,
} from "@compozy/ui/icons";

import {
  Pill,
  ToolCallRow,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  type ToolCallStatus,
} from "@compozy/ui";

import { useTranscriptCopy } from "./use-transcript-copy";
import { UnifiedToolInspector, type InspectorProps } from "./inspector";
import { hasDetails, isAutomaticApproval, matchesCall } from "./details";
import type { ToolFixture } from "./types";

const icons = {
  read: FileText,
  write: FilePlus2,
  edit: FilePenLine,
  move: ArrowRightLeft,
  delete: Trash2,
  execute: Terminal,
  search: Search,
  list: FolderOpen,
  toolSearch: Search,
  fetch: Globe,
  mcp: Plug,
  other: Wrench,
};

function verbFor(call: ToolFixture, t: ReturnType<typeof useTranscriptCopy>) {
  if (call.friendlyVerb) return call.friendlyVerb;
  const kind = call.intent ?? call.category;
  const name = call.toolName.split("__").at(-1)?.replaceAll("_", " ") ?? "";
  if (kind === "mcp") return name.charAt(0).toUpperCase() + name.slice(1);
  const unexecuted = call.outcome === "timed_out" || call.outcome === "declined";
  const verb = t.verbs[kind][call.outcome === "running" ? 0 : unexecuted ? 2 : 1];
  return kind === "other" ? verb + " " + name : verb;
}

// Until S4 the primitive has one glyph-free, non-success terminal state.
function rowStatus(call: ToolFixture): ToolCallStatus {
  switch (call.outcome) {
    case "completed":
      return "success";
    case "running":
      return "running";
    case "failed":
      return call.absorbed ? "absorbed" : "failed";
    default:
      return "stopped";
  }
}

interface RowProps extends InspectorProps {
  defaultExpanded?: boolean;
  onRail?: boolean;
}

function toolRowStatModel(call: ToolFixture, t: ReturnType<typeof useTranscriptCopy>) {
  const { diff, outcome, server, exitCode, origin } = call;
  const exit = outcome === "failed" && exitCode !== undefined ? t.exit + " " + exitCode : undefined;
  const chip =
    outcome === "completed" || outcome === "running" || outcome === "failed"
      ? undefined
      : t[outcome];
  const tone: "warning" | "neutral" = outcome === "timed_out" ? "warning" : "neutral";
  const diffLabel = diff ? t.diff(diff.added, diff.removed) : undefined;
  const statLabel = [server, origin, diffLabel, exit ?? chip].filter(Boolean).join(" · ");
  return { diff, origin, server, exit, chip, tone, statLabel };
}

function ToolRowStats({ model }: { model: ReturnType<typeof toolRowStatModel> }) {
  const { diff, origin, server, exit, chip, tone } = model;
  return (
    <>
      {diff ? (
        <>
          <span className="text-success">+{diff.added}</span>
          <span className="text-muted-foreground">−{diff.removed}</span>
        </>
      ) : null}
      {origin ? (
        <span className="font-sans text-transcript-caption text-subtle">{origin}</span>
      ) : null}
      {server ? (
        <Pill mono size="sm" tone="neutral">
          {server}
        </Pill>
      ) : null}
      {exit ? (
        <Pill mono size="xs" tone="destructive">
          {exit}
        </Pill>
      ) : null}
      {chip ? (
        <Pill tone={tone} size="xs">
          {chip}
        </Pill>
      ) : null}
    </>
  );
}

export function UnifiedToolRow({
  call,
  permissions = [],
  defaultExpanded = false,
  onRail = false,
}: RowProps) {
  const t = useTranscriptCopy();
  const locale = useLocale();
  const attached = permissions.filter(
    item => isAutomaticApproval(item) && matchesCall(item, call.id)
  );
  const model = toolRowStatModel(call, t);
  const target =
    call.intent === "search" && locale === "pt-BR"
      ? call.target?.replace(" in ", " em ")
      : call.target;
  const line = (
    <ToolCallRow
      data-outcome={outcomeFor(call)}
      data-call-id={call.id}
      icon={onRail ? null : icons[call.intent ?? call.category]}
      toolName={<span>{verbFor(call, t)}</span>}
      preview={target}
      status={rowStatus(call)}
      defaultExpanded={defaultExpanded}
      statLabel={model.statLabel}
      stat={model.statLabel ? <ToolRowStats model={model} /> : undefined}
    >
      {hasDetails(call, attached) ? (
        <UnifiedToolInspector call={call} permissions={attached} />
      ) : null}
    </ToolCallRow>
  );
  if (!target || target.length < 48) return line;
  return (
    <Tooltip>
      <TooltipTrigger render={<div className="min-w-0" />} delay={500}>
        {line}
      </TooltipTrigger>
      <TooltipContent className="max-w-xs font-mono wrap-anywhere">{target}</TooltipContent>
    </Tooltip>
  );
}

function outcomeFor(call: ToolFixture) {
  return call.outcome;
}
