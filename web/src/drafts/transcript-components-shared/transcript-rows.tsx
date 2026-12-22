/**
 * Transcript tool rows, folded turns (Decision D1), and provenance-tagged operator turns.
 * Split from `session-transcript-frame.tsx` to keep every source file comfortably under 500 lines.
 */
import type { ToolUseResult } from "@compozy/client-core";
import { Clock3, Layers } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  CopyIconButton,
  Pill,
  ToolCallRow,
  TranscriptDisclosure,
  cn,
  type ToolCallStatus,
} from "@compozy/ui";

import { ExpandedToolContent } from "@/systems/session/components/tool-renderers/expanded-tool-content";
import { resolveToolDisplay, type ToolDisplay } from "@/systems/session/lib/tool-display";
import type { UIMessage } from "@/systems/session/types";

import { ExtensionMark } from "./extension-mark";

function formatCopyPayload(
  toolName: string,
  input?: Record<string, unknown>,
  result?: ToolUseResult,
  error?: string
): string {
  try {
    return JSON.stringify(
      {
        tool: toolName,
        input: input ?? {},
        output: result ?? null,
        ...(error ? { error } : {}),
      },
      null,
      2
    );
  } catch {
    return toolName;
  }
}

export interface TranscriptToolRowProps {
  /** Raw tool id, e.g. `ext__linear__get_issue`, `Read`, `Grep`. */
  toolName: string;
  /** Optional explicit verb override for extension tools (e.g. "Fetched", "Couldn't fetch"). */
  verb?: string;
  /** Optional explicit preview text (e.g. "linear.get_issue · COMP-2481"). */
  preview?: string;
  previewVariant?: "chip" | "code" | "text";
  /** Optional extension id to display its brand mark in the row icon well. */
  extensionId?: string;
  extensionTitle?: string;
  status?: ToolCallStatus;
  /** Optional trailing stat matching `SessionToolCallRow` (e.g. "failed" for `status="absorbed"`). */
  stat?: ReactNode;
  statLabel?: string;
  input?: Record<string, unknown>;
  result?: ToolUseResult;
  errorMessage?: string;
  defaultExpanded?: boolean;
  /** Render without leading icon well when inside an expanded turn-fold rail. */
  onRail?: boolean;
  /**
   * Component block, pending skeleton, or render-failure notice attached directly below
   * this tool row (S1). Indented to `--spacing-transcript-detail-indent` on desktop.
   */
  attached?: ReactNode;
  /** `"notice"` tightens the row-to-notice gap to 4 px (`mt-1`); `"card"` keeps 8 px (`mt-2`). */
  attachedDensity?: "card" | "notice";
}

const ABSORBED_STAT = <span className="text-subtle">failed</span>;

interface ToolRowDisplay {
  failed: boolean;
  verb: string;
  preview?: string;
  previewVariant: "chip" | "code" | "text";
  icon: ToolDisplay["icon"];
  stat?: ReactNode;
  statLabel?: string;
}

/** Resolves verb, preview, and stat like production `SessionToolCallRow` (ADR-009). */
function toolRowDisplay({
  toolName,
  verb,
  preview,
  previewVariant,
  status,
  stat,
  statLabel,
  input,
  errorMessage,
}: Pick<
  TranscriptToolRowProps,
  | "toolName"
  | "verb"
  | "preview"
  | "previewVariant"
  | "stat"
  | "statLabel"
  | "input"
  | "errorMessage"
> & { status: ToolCallStatus }): ToolRowDisplay {
  const tense = status === "pending" || status === "running" ? "active" : "past";
  const display = resolveToolDisplay({ toolName, args: input }, tense);
  const failed = status === "failed" || status === "absorbed";
  const absorbed = status === "absorbed";
  const fallbackPreview = failed
    ? (errorMessage?.split(/\r?\n/u)[0] ?? "Tool call failed")
    : display.target;
  const fallbackVariant =
    failed && !preview ? "text" : display.targetKind === "text" ? "text" : "chip";
  return {
    failed,
    verb: verb ?? display.verb,
    preview: preview ?? fallbackPreview,
    previewVariant: previewVariant ?? fallbackVariant,
    icon: display.icon,
    // Absorbed failures carry the subtle `"failed"` word.
    stat: stat ?? (absorbed ? ABSORBED_STAT : undefined),
    statLabel: statLabel ?? (absorbed ? "failed" : undefined),
  };
}

function toolRowMessage(
  toolName: string,
  failed: boolean,
  input?: Record<string, unknown>,
  result?: ToolUseResult
): UIMessage {
  return {
    id: `msg-${toolName}`,
    role: "tool_result",
    content: "",
    toolName,
    toolInput: input,
    toolResult: result,
    toolError: failed,
    timestamp: 1_765_290_600_000,
  };
}

function AttachedBlock({ density, children }: { density: "card" | "notice"; children: ReactNode }) {
  return (
    <div
      className={cn(
        "pl-0 @[460px]/transcript:pl-transcript-detail-indent",
        density === "notice" ? "mt-1" : "mt-2"
      )}
      data-slot="transcript-attached-block"
    >
      {children}
    </div>
  );
}

/**
 * Draft-safe tool row built from `@compozy/ui` `ToolCallRow` + `resolveToolDisplay` +
 * `ExpandedToolContent`. Mirrors production `SessionToolCallRow` without touching the network.
 */
export function TranscriptToolRow({
  status = "success",
  defaultExpanded = false,
  onRail = false,
  attached,
  attachedDensity = "card",
  ...props
}: TranscriptToolRowProps) {
  const { toolName, extensionId, extensionTitle, input, result, errorMessage } = props;
  const row = toolRowDisplay({ ...props, status });
  const extensionIcon = extensionId ? (
    <ExtensionMark
      className="size-3.5 text-subtle"
      extensionId={extensionId}
      extensionTitle={extensionTitle ?? extensionId}
      size="xs"
    />
  ) : null;
  const icon = onRail ? null : (extensionIcon ?? row.icon);
  const hasBody = Boolean(input || result || errorMessage);

  return (
    <div className="flex min-w-0 flex-col" data-slot="transcript-tool-unit">
      <ToolCallRow
        actions={
          <CopyIconButton
            className="text-subtle hover:text-fg"
            copiedLabel="Tool details copied"
            copyFailedLabel="Couldn't copy tool details"
            copyLabel="Copy tool details"
            value={formatCopyPayload(toolName, input, result, errorMessage)}
          />
        }
        defaultExpanded={defaultExpanded}
        errorMessage={row.failed ? errorMessage : undefined}
        icon={icon}
        preview={row.preview ? <span title={row.preview}>{row.preview}</span> : undefined}
        previewVariant={row.previewVariant}
        stat={row.stat}
        statLabel={row.statLabel}
        status={status}
        toolName={row.verb}
      >
        {hasBody ? (
          <ExpandedToolContent message={toolRowMessage(toolName, row.failed, input, result)} />
        ) : null}
      </ToolCallRow>
      {attached ? <AttachedBlock density={attachedDensity}>{attached}</AttachedBlock> : null}
    </div>
  );
}

export interface FoldedToolTurnProps {
  /** Folded turn summary, e.g. "Worked for 12s · Read 1 file · Searched 1 pattern · Used 2 tools". */
  summary: string;
  /** The folded tool rows revealed beside the spine when expanded. */
  rows: ReactNode;
  /**
   * Decision D1: cards produced by tools in this turn stay visible below the fold line in call
   * order, each carrying a quiet `from <tool>` attribution in its header.
   */
  cards: ReactNode;
  defaultExpanded?: boolean;
}

/**
 * Finished turn with multiple tool calls (Decision D1): the tool rows fold behind
 * `TranscriptDisclosure variant="turn"`, while produced component cards remain visible below.
 */
export function FoldedToolTurn({
  summary,
  rows,
  cards,
  defaultExpanded = false,
}: FoldedToolTurnProps) {
  const [expanded, setExpanded] = useState(defaultExpanded);
  return (
    <div className="flex min-w-0 flex-col gap-2.5" data-slot="folded-tool-turn">
      <div className="min-w-0" data-open={expanded}>
        <TranscriptDisclosure
          className="max-w-full min-w-0"
          expanded={expanded}
          icon={<Clock3 aria-hidden="true" className="size-3.5 shrink-0 text-faint" />}
          label={<span className="tabular-nums">{summary}</span>}
          onToggle={() => setExpanded(prev => !prev)}
          variant="turn"
        />
        <div
          aria-hidden={!expanded}
          className={
            expanded
              ? "session-fold-body session-rail mt-1 flex min-w-0 flex-col gap-0.5"
              : undefined
          }
          hidden={!expanded}
          inert={!expanded}
        >
          {expanded ? rows : null}
        </div>
      </div>
      <div className="flex min-w-0 flex-col gap-3" data-slot="folded-turn-cards">
        {cards}
      </div>
    </div>
  );
}

export interface UserTurnWithProvenanceProps {
  children: ReactNode;
  /** Component title shown in the quiet provenance chip below the bubble (e.g. "CI run"). */
  via: string;
}

/**
 * Operator message sent via a component card's `prompt_session` action (map §3.9, US-007.AC-2).
 * Renders the standard right-aligned bubble with a quiet `via {title}` pill matching `SessionOriginPill`.
 */
export function UserTurnWithProvenance({ children, via }: UserTurnWithProvenanceProps) {
  return (
    <div className="flex w-full justify-end">
      <div className="flex max-w-[640px] min-w-0 flex-col items-end gap-1.5">
        <div className="w-fit max-w-full min-w-0 rounded-lg bg-surface-2 px-5 py-4 text-card-title leading-relaxed text-fg [overflow-wrap:anywhere]">
          {children}
        </div>
        <Pill
          className="min-w-0 shrink overflow-hidden"
          data-slot="component-message-provenance"
          size="xs"
        >
          <Layers aria-hidden="true" className="shrink-0 text-subtle" />
          <span className="shrink-0">via</span>{" "}
          <span className="min-w-0 max-w-[22ch] truncate text-fg">{via}</span>
        </Pill>
      </div>
    </div>
  );
}
