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
  const { diff, outcome, server, exitCode, origin } = call;
  const exit = outcome === "failed" && exitCode !== undefined ? t.exit + " " + exitCode : undefined;
  const chip = outcome === "completed" || outcome === "running" || exit ? undefined : t[outcome];
  const tone =
    outcome === "failed" && !call.absorbed
      ? "destructive"
      : outcome === "timed_out"
        ? "warning"
        : "neutral";
  const diffLabel = diff ? t.diff(diff.added, diff.removed) : undefined;
  const statLabel = [server, origin, diffLabel, exit ?? chip].filter(Boolean).join(" · ");
  const target =
    call.intent === "search" && locale === "pt-BR"
      ? call.target?.replace(" in ", " em ")
      : call.target;
  const line = (
    <ToolCallRow
      className="[&_[data-slot=tool-call-row-preview]]:line-clamp-none [&_[data-slot=tool-call-row-preview]]:wrap-anywhere [&_[data-slot=tool-call-row-preview]]:whitespace-normal"
      data-outcome={outcome}
      data-call-id={call.id}
      icon={onRail ? null : icons[call.intent ?? call.category]}
      toolName={<span>{verbFor(call, t)}</span>}
      preview={target}
      status={rowStatus(call)}
      defaultExpanded={defaultExpanded}
      statLabel={statLabel}
      stat={
        statLabel ? (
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
        ) : undefined
      }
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
