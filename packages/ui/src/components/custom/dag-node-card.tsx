"use client";

import type { ReactNode } from "react";

import { RotateCcw } from "../../icons";
import { cn } from "../../lib/utils";
import { StateGlyph, type StateGlyphState } from "./state-glyph";

export type DagNodeStatus = "done" | "running" | "waiting" | "attention" | "failed" | "queued";

export interface DagNodeCardProps {
  /** Optional short identifier (shown only when provided; keep omitted for calm plain cards). */
  code?: string;
  /** Concise readable title at native product type scale (`text-small-body`). */
  title: string;
  /** Optional grouping label (for example `"Backend"`, `"Interface"`, `"Guide"`). */
  group?: string;
  status: DagNodeStatus;
  /** True when this node sits on the critical path; draws a calm neutral left edge accent. */
  critical?: boolean;
  selected?: boolean;
  dimmed?: boolean;
  compact?: boolean;
  /** Optional owner avatar (14 to 16 px). */
  avatar?: ReactNode;
  /** Optional footer meta (hidden when omitted so cards stay calm). */
  meta?: string;
  /** Optional count of fix rounds (shown quietly as `"1 fix"` / `"2 fixes"`). */
  returns?: number;
  className?: string;
}

const STATUS_WORD: Record<DagNodeStatus, string> = {
  done: "Done",
  running: "Running",
  waiting: "Waiting",
  attention: "Needs you",
  failed: "Failed",
  queued: "Up next",
};

function returnsLabel(count: number): string {
  return `Sent back for ${count} ${count === 1 ? "fix" : "fixes"}`;
}

const STATUS_TO_GLYPH: Record<DagNodeStatus, StateGlyphState> = {
  done: "done",
  running: "running",
  waiting: "delegated",
  attention: "attention",
  failed: "failed",
  queued: "queued",
};

/**
 * Calm fixed-width dependency DAG node card. Shows status, group, and a readable 13 px
 * plain title by default; technical IDs, commits, and session owners open in the detail card.
 */
export function DagNodeCard({
  code,
  title,
  group,
  status,
  critical = false,
  selected = false,
  dimmed = false,
  compact = false,
  avatar,
  meta,
  returns = 0,
  className,
}: DagNodeCardProps) {
  const glyph = STATUS_TO_GLYPH[status];

  return (
    <div
      className={cn(
        "relative flex min-w-0 flex-col overflow-hidden rounded-lg border text-left transition-colors duration-fast ease-out motion-reduce:transition-none",
        compact ? "w-[124px] gap-1 px-2.5 py-1.5" : "w-[124px] gap-1 px-2.5 py-2",
        selected
          ? "border-line-focus bg-selected text-fg-strong shadow-card"
          : status === "running"
            ? "border-line-strong bg-surface-2 text-fg-strong"
            : status === "done"
              ? "border-line bg-canvas text-fg hover:border-line-strong"
              : "border-line bg-canvas-soft text-fg hover:border-line-strong",
        status === "queued" && !selected && "border-dashed",
        dimmed && !selected && "opacity-40",
        className
      )}
      data-critical={critical ? "true" : undefined}
      data-selected={selected ? "true" : undefined}
      data-slot="dag-node-card"
      data-status={status}
      title={code ? `${code}: ${title}` : title}
    >
      {critical ? (
        <span
          aria-hidden="true"
          className="pointer-events-none absolute inset-y-0 left-0 w-0.5 bg-fg-2"
        />
      ) : null}

      <div className="flex min-w-0 items-center gap-1.5">
        <StateGlyph
          label={STATUS_WORD[status]}
          size="sm"
          state={glyph}
          still={status !== "running"}
        />
        {code ? (
          <span className="shrink-0 font-mono text-mono-id font-medium text-fg-strong">{code}</span>
        ) : null}
        {group ? <span className="whitespace-nowrap text-xs text-subtle">{group}</span> : null}
      </div>

      <div className="flex min-w-0 items-center justify-between gap-1.5">
        <span
          className={cn(
            "min-w-0 flex-1 truncate text-small-body leading-snug font-medium",
            status === "queued" && !selected ? "text-muted-foreground" : "text-fg-strong"
          )}
        >
          {title}
        </span>
        {returns > 0 ? (
          <span
            className="inline-flex shrink-0 items-center gap-0.5 whitespace-nowrap rounded-pill bg-surface-2 px-1 py-0.5 text-micro text-muted-foreground tabular-nums"
            data-slot="dag-node-card-returns"
            title={returnsLabel(returns)}
          >
            <RotateCcw aria-hidden="true" className="size-2.5" />
            <span aria-hidden="true">{returns}</span>
            <span className="sr-only">{returnsLabel(returns)}</span>
          </span>
        ) : null}
      </div>

      {!compact && (avatar || meta) ? (
        <div className="flex min-w-0 items-center gap-1.5 text-xs text-subtle">
          {avatar ? <span className="shrink-0">{avatar}</span> : null}
          {meta ? <span className="min-w-0 truncate font-mono text-mono-id">{meta}</span> : null}
        </div>
      ) : null}
    </div>
  );
}
