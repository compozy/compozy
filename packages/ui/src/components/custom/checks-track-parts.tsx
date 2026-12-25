"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import type { KeyboardEvent } from "react";

import { Check, ChevronRight } from "../../icons";
import { cn } from "../../lib/utils";
import {
  CHECK_STATUS_WORD,
  CHECKS_GRID_CLASS,
  CHECKS_UNTIMED_GRID_CLASS,
  checkBarGeometry,
  checkTimeLabel,
  hasCheckDetail,
  type CheckTrackItem,
  type CheckTrackStatus,
} from "./checks-track-model";
import { Disclosure } from "./disclosure";
import { StateGlyph } from "./state-glyph";

function CheckStatusMark({ status }: { status: CheckTrackStatus }) {
  if (status === "passed") {
    return (
      <span className="grid size-4 shrink-0 place-items-center rounded-pill border border-line-strong bg-surface-2 text-fg-2">
        <Check aria-hidden="true" className="size-2.5 stroke-[2.5]" />
      </span>
    );
  }
  if (status === "running") {
    return (
      <span className="grid size-4 shrink-0 place-items-center rounded-pill border border-fg-2 bg-canvas">
        <StateGlyph size="sm" state="running" />
      </span>
    );
  }
  if (status === "failed") {
    return (
      <span className="grid size-4 shrink-0 place-items-center rounded-pill border border-line-strong bg-canvas">
        <StateGlyph size="sm" state="failed" still />
      </span>
    );
  }
  return (
    <span className="grid size-4 shrink-0 place-items-center rounded-pill bg-canvas">
      <span className="size-2 rounded-pill border border-dashed border-line-strong bg-canvas" />
    </span>
  );
}

function barToneClass(status: CheckTrackStatus, isSlowest: boolean): string {
  if (status === "running") return "border-fg-2 bg-viz-bar";
  if (status === "failed") return "border-line-strong bg-surface-2";
  return isSlowest ? "border-line-strong bg-viz-bar/75" : "border-line bg-surface-2";
}

function CheckWaterfallBar({
  item,
  scaleMs,
  isSlowest,
}: {
  item: CheckTrackItem;
  scaleMs: number;
  isSlowest: boolean;
}) {
  const { leftPct, widthPct } = checkBarGeometry(item, scaleMs);
  const placement = { left: `${leftPct}%`, width: `${widthPct}%` };
  const idle = item.status === "pending" || item.status === "skipped";

  return (
    <div
      aria-hidden="true"
      className="relative h-4 w-full overflow-hidden rounded-xs bg-canvas-soft"
      data-slot="checks-track-bar-rail"
    >
      <span className="pointer-events-none absolute inset-y-0 left-1/2 w-px bg-line-soft" />
      {idle ? (
        <span
          className="absolute top-1/2 h-2.5 -translate-y-1/2 rounded-xs border border-dashed border-line-strong bg-canvas"
          style={placement}
        />
      ) : (
        <span
          className={cn(
            "absolute top-1/2 flex h-2.5 -translate-y-1/2 items-center justify-end overflow-hidden rounded-xs border",
            barToneClass(item.status, isSlowest)
          )}
          style={placement}
        >
          {item.status === "running" ? (
            <span className="h-full w-1 shrink-0 animate-pulse bg-fg-strong motion-reduce:animate-none" />
          ) : null}
        </span>
      )}
    </div>
  );
}

function labelToneClass(status: CheckTrackStatus): string {
  if (status === "failed" || status === "running") return "font-medium text-fg-strong";
  if (status === "pending" || status === "skipped") return "text-muted-foreground";
  return "text-fg";
}

function CheckDetail({ item }: { item: CheckTrackItem }) {
  const locale = useLocale();
  return (
    <div
      className="flex flex-col gap-3 border-t border-line-soft bg-canvas-soft p-3.5 text-small-body"
      data-slot="checks-track-detail"
    >
      {item.detail ? <p className="m-0 leading-relaxed text-fg">{item.detail}</p> : null}
      {item.repairNote ? (
        <div className="flex items-center gap-2 text-xs text-fg-2">
          <StateGlyph size="sm" state="running" />
          <span>{item.repairNote}</span>
        </div>
      ) : null}
      {item.excerpt ? (
        <Disclosure
          label={m.ui_controls_technical_details({}, { locale })}
          size="sm"
          variant="inline"
        >
          <pre className="m-0 overflow-x-auto rounded-md border border-line bg-canvas px-3 py-2 font-mono text-xs leading-relaxed whitespace-pre-wrap text-fg">
            {item.excerpt}
          </pre>
        </Disclosure>
      ) : null}
    </div>
  );
}

/** One check: status mark, label, waterfall bar and time. Rows with detail expand in place. */
export function CheckTrackRow({
  item,
  scaleMs,
  isSlowest,
  expanded,
  tabIndex,
  rowRef,
  onToggle,
  onKeyDown,
  timed = true,
}: {
  item: CheckTrackItem;
  scaleMs: number;
  isSlowest: boolean;
  expanded: boolean;
  tabIndex: 0 | -1;
  rowRef: (element: HTMLButtonElement | null) => void;
  onToggle: () => void;
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void;
  /** False drops the waterfall bar and lets the label wrap. */
  timed?: boolean;
}) {
  const locale = useLocale();
  const hasDetail = hasCheckDetail(item);

  return (
    <li className="flex flex-col">
      <button
        aria-expanded={hasDetail ? expanded : undefined}
        className={cn(
          "grid min-h-10 w-full items-center gap-2.5 px-3 py-2 text-left outline-none",
          timed ? CHECKS_GRID_CLASS : CHECKS_UNTIMED_GRID_CLASS,
          "transition-colors duration-fast focus-visible:shadow-focus-ring",
          hasDetail && "hover:bg-surface-2",
          expanded && "bg-selected"
        )}
        data-check-id={item.id}
        data-slot="checks-track-row"
        data-status={item.status}
        onClick={onToggle}
        onKeyDown={onKeyDown}
        ref={rowRef}
        tabIndex={tabIndex}
        type="button"
      >
        <span className="flex min-w-0 items-center gap-2">
          <CheckStatusMark status={item.status} />
          <span
            className={cn(
              "min-w-0 text-meta",
              timed ? "truncate" : "leading-snug text-pretty",
              labelToneClass(item.status)
            )}
            title={item.label}
          >
            {item.label}
            <span className="sr-only">, {CHECK_STATUS_WORD[item.status]({}, { locale })}</span>
          </span>
          {hasDetail ? (
            <ChevronRight
              aria-hidden="true"
              className={cn(
                "size-3 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none",
                expanded && "rotate-90"
              )}
            />
          ) : null}
        </span>

        {timed ? <CheckWaterfallBar isSlowest={isSlowest} item={item} scaleMs={scaleMs} /> : null}

        <span
          className={cn(
            "shrink-0 whitespace-nowrap text-right text-xs tabular-nums",
            item.status === "running" ? "font-medium text-fg" : "text-subtle"
          )}
        >
          {checkTimeLabel(item, locale)}
        </span>
      </button>

      {expanded ? <CheckDetail item={item} /> : null}
    </li>
  );
}
