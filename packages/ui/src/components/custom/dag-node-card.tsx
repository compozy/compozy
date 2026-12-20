"use client";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";

import * as m from "@compozy/i18n/messages/ui_controls";
import type { ReactNode } from "react";

import { RotateCcw } from "../../icons";
import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import { StateGlyph, type StateGlyphState } from "./state-glyph";

export type DagNodeStatus = "done" | "running" | "waiting" | "attention" | "failed" | "queued";

export interface DagNodeCardProps {
  /** Optional short identifier (shown only when provided; keep omitted for calm plain cards). */
  code?: string;
  /** Concise readable title at native product type scale (`text-small-body`). */
  title: string;
  /**
   * Full name behind a short `title`. It shows in the tooltip and to screen readers. A long
   * title without it ends with an ellipsis and shows whole in the tooltip.
   */
  fullTitle?: string;
  /** Card width in pixels, sized by the host layout from the shown title. Default 124. */
  width?: number;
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

const STATUS_WORD = {
  done: m.ui_controls_done,
  running: m.ui_controls_running,
  waiting: m.ui_controls_waiting,
  attention: m.ui_controls_needs_you,
  failed: m.ui_controls_failed,
  queued: m.ui_controls_up_next,
} satisfies Record<DagNodeStatus, () => string>;

function returnsLabel(count: number, locale: Locale): string {
  return count === 1
    ? m.ui_controls_sent_back_for_1_fix({}, { locale })
    : m.ui_controls_sent_back_for_fixes({ count: count.toLocaleString(locale) }, { locale });
}

const STATUS_TO_GLYPH: Record<DagNodeStatus, StateGlyphState> = {
  done: "done",
  running: "running",
  waiting: "delegated",
  attention: "attention",
  failed: "failed",
  queued: "queued",
};

function dataFlag(on: boolean): "true" | undefined {
  return on ? "true" : undefined;
}

function surfaceClass(status: DagNodeStatus, selected: boolean): string {
  if (selected) return "border-line-focus bg-selected text-fg-strong shadow-card";
  if (status === "running") return "border-line-strong bg-surface-2 text-fg-strong";
  if (status === "done") return "border-line bg-canvas text-fg hover:border-line-strong";
  return "border-line bg-canvas-soft text-fg hover:border-line-strong";
}

/** Pure class resolver for the card shell: size, surface, queued dash and dimming. */
function dagNodeCardClass({
  status,
  selected,
  dimmed,
  compact,
}: {
  status: DagNodeStatus;
  selected: boolean;
  dimmed: boolean;
  compact: boolean;
}): string {
  return cn(
    "relative flex min-w-0 flex-col overflow-hidden rounded-lg border text-left transition-colors duration-fast ease-out motion-reduce:transition-none",
    compact ? "w-[124px] gap-1 px-2.5 py-1.5" : "w-[124px] gap-1 px-2.5 py-2",
    surfaceClass(status, selected),
    status === "queued" && !selected && "border-dashed",
    dimmed && !selected && "opacity-40"
  );
}

function DagNodeReturnsBadge({ returns }: { returns: number }) {
  const locale = useLocale();
  return (
    <span
      className="inline-flex shrink-0 items-center gap-0.5 whitespace-nowrap rounded-pill bg-surface-2 px-1 py-0.5 text-micro text-muted-foreground tabular-nums"
      data-slot="dag-node-card-returns"
      title={returnsLabel(returns, locale)}
    >
      <RotateCcw aria-hidden="true" className="size-2.5" />
      <span aria-hidden="true">{returns}</span>
      <span className="sr-only">{returnsLabel(returns, locale)}</span>
    </span>
  );
}

function DagNodeFooter({ avatar, meta }: { avatar?: ReactNode; meta?: string }) {
  return (
    <div className="flex min-w-0 items-center gap-1.5 text-xs text-subtle">
      {avatar ? <span className="shrink-0">{avatar}</span> : null}
      {meta ? <span className="min-w-0 truncate font-mono text-mono-id">{meta}</span> : null}
    </div>
  );
}

/** The shown title: one line that ends with an ellipsis, plus the full name for screen readers. */
function DagNodeTitle({
  title,
  fullTitle,
  muted,
}: {
  title: string;
  fullTitle?: string;
  muted: boolean;
}) {
  const hasFull = Boolean(fullTitle) && fullTitle !== title;
  return (
    <span
      className={cn(
        "min-w-0 flex-1 truncate text-small-body leading-snug font-medium",
        muted ? "text-muted-foreground" : "text-fg-strong"
      )}
      data-slot="dag-node-card-title"
    >
      <span aria-hidden={hasFull ? "true" : undefined}>{title}</span>
      {hasFull ? <span className="sr-only">{fullTitle}</span> : null}
    </span>
  );
}

/**
 * Calm dependency DAG node card. Shows status, group, and a readable 13 px plain title that
 * ends with an ellipsis when it does not fit; the full name shows in a tooltip. Technical IDs,
 * commits, and session owners open in the detail card.
 */
export function DagNodeCard({
  code,
  title,
  fullTitle,
  width,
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
  const locale = useLocale();
  const showFooter = !compact && Boolean(avatar || meta);
  const name = fullTitle || title;

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <div
            className={cn(dagNodeCardClass({ status, selected, dimmed, compact }), className)}
            data-critical={dataFlag(critical)}
            data-selected={dataFlag(selected)}
            data-slot="dag-node-card"
            data-status={status}
            style={width ? { width } : undefined}
          />
        }
      >
        {critical ? (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute inset-y-0 left-0 w-0.5 bg-fg-2"
          />
        ) : null}

        <div className="flex min-w-0 items-center gap-1.5">
          <StateGlyph
            label={STATUS_WORD[status]({}, { locale })}
            size="sm"
            state={STATUS_TO_GLYPH[status]}
            still={status !== "running"}
          />
          {code ? (
            <span className="shrink-0 font-mono text-mono-id font-medium text-fg-strong">
              {code}
            </span>
          ) : null}
          {group ? (
            <span className="min-w-0 truncate whitespace-nowrap text-xs text-subtle">{group}</span>
          ) : null}
        </div>

        <div className="flex min-w-0 items-center justify-between gap-1.5">
          <DagNodeTitle
            fullTitle={fullTitle}
            muted={status === "queued" && !selected}
            title={title}
          />
          {returns > 0 ? <DagNodeReturnsBadge returns={returns} /> : null}
        </div>

        {showFooter ? <DagNodeFooter avatar={avatar} meta={meta} /> : null}
      </TooltipTrigger>
      <TooltipContent className="max-w-64 whitespace-normal">
        {code ? `${code}: ${name}` : name}
      </TooltipContent>
    </Tooltip>
  );
}
