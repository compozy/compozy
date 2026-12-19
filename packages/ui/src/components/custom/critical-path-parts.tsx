"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import type { KeyboardEvent } from "react";

import { ArrowRight, X } from "../../icons";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import { StateGlyph, type StateGlyphState } from "./state-glyph";
import type { CriticalPathSpanStatus, PlacedCriticalSpan } from "./critical-path-layout";
import {
  CRITICAL_PATH_BAR_H,
  CRITICAL_PATH_ROW_H,
  formatCompactDuration,
} from "./critical-path-routing";

const STATUS_TO_GLYPH: Record<CriticalPathSpanStatus, StateGlyphState> = {
  done: "done",
  running: "running",
  waiting: "delegated",
  attention: "attention",
  failed: "failed",
  queued: "queued",
};

const STATUS_WORD = {
  done: m.ui_controls_done,
  running: m.ui_controls_running,
  waiting: m.ui_controls_waiting,
  attention: m.ui_controls_needs_you,
  failed: m.ui_controls_failed,
  queued: m.ui_controls_up_next,
} satisfies Record<CriticalPathSpanStatus, () => string>;

/** Calm neutral surfaces; only the small StateGlyph carries amber or red meaning. */
function spanBarClass(item: PlacedCriticalSpan, selected: boolean): string {
  const { status } = item.span;
  if (selected) return "border-line-strong bg-selected text-fg-strong";
  if (status === "failed" || status === "attention") {
    return "border-line-strong bg-surface-2 text-fg-strong";
  }
  if (item.isCritical) {
    if (status === "running") return "border-line-strong bg-viz-bar text-fg-strong";
    if (status === "done") return "border-line-strong bg-surface-2 text-fg";
    return "border-dashed border-line-strong bg-canvas-soft text-fg-2";
  }
  if (status === "running") return "border-line bg-surface-2 text-fg";
  if (status === "done") return "border-line bg-canvas text-muted-foreground";
  return "border-dashed border-line bg-canvas text-subtle";
}

export interface CriticalSpanBarProps {
  item: PlacedCriticalSpan;
  selected: boolean;
  tabIndex: number;
  buttonRef: (el: HTMLButtonElement | null) => void;
  onSelect: () => void;
  onHoverChange: (hovered: boolean) => void;
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void;
}

export function CriticalSpanBar({
  item,
  selected,
  tabIndex,
  buttonRef,
  onSelect,
  onHoverChange,
  onKeyDown,
}: CriticalSpanBarProps) {
  const locale = useLocale();
  const { span } = item;
  const barTopPx = item.topPx + (CRITICAL_PATH_ROW_H - CRITICAL_PATH_BAR_H) / 2;
  const faceLabel = span.shortLabel ?? span.code ?? span.label;
  const durationNote = span.estimatedSlot
    ? STATUS_WORD[span.status]({}, { locale })
    : `${formatCompactDuration(span.durationMs, locale)} · ${STATUS_WORD[span.status]({}, { locale })}`;

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            aria-label={`${span.code ? `${span.code} ` : ""}${span.label}: ${durationNote}${item.isCritical ? m.ui_controls_on_critical_path({}, { locale }) : ""}`}
            aria-pressed={selected}
            className={cn(
              "absolute flex items-center gap-1.5 overflow-hidden rounded-md border px-2.5 text-left text-xs font-medium outline-none",
              "transition-colors duration-fast ease-out hover:border-line-strong focus-visible:z-20 focus-visible:shadow-focus-ring",
              spanBarClass(item, selected),
              item.isCritical ? "z-10" : "z-0"
            )}
            data-critical={item.isCritical ? "true" : undefined}
            data-slot="critical-path-bar"
            data-span-id={span.id}
            data-status={span.status}
            onBlur={() => onHoverChange(false)}
            onClick={onSelect}
            onFocus={() => onHoverChange(true)}
            onKeyDown={onKeyDown}
            onMouseEnter={() => onHoverChange(true)}
            onMouseLeave={() => onHoverChange(false)}
            ref={buttonRef}
            style={{
              left: `${item.startPct}%`,
              width: `${item.widthPct}%`,
              top: barTopPx,
              height: CRITICAL_PATH_BAR_H,
            }}
            tabIndex={tabIndex}
            type="button"
          />
        }
      >
        <StateGlyph
          className="shrink-0"
          size="sm"
          state={STATUS_TO_GLYPH[span.status]}
          still={span.status !== "running"}
        />
        <span className="min-w-0 truncate whitespace-nowrap" data-slot="critical-path-bar-label">
          {faceLabel}
        </span>
      </TooltipTrigger>
      <TooltipContent className="max-w-64 whitespace-normal">
        <div className="flex flex-col gap-0.5">
          <span className="font-medium text-fg-strong">
            {span.code ? `${span.code} · ` : ""}
            {span.label}
          </span>
          <span className="text-micro text-muted-foreground">
            {durationNote}
            {item.isCritical ? m.ui_controls_critical_path({}, { locale }) : ""}
            {span.rounds && span.rounds > 1
              ? m.ui_controls_round({ rounds: span.rounds }, { locale })
              : ""}
          </span>
        </div>
      </TooltipContent>
    </Tooltip>
  );
}

export interface CriticalSpanInspectorProps {
  item: PlacedCriticalSpan;
  allById: ReadonlyMap<string, PlacedCriticalSpan>;
  onSelectSpan: (id: string) => void;
  onClose: () => void;
  onInspectAction?: (spanId: string) => void;
  inspectActionLabel?: string;
}

export function CriticalSpanInspector({
  item,
  allById,
  onSelectSpan,
  onClose,
  onInspectAction,
  inspectActionLabel: providedInspectActionLabel,
}: CriticalSpanInspectorProps) {
  const locale = useLocale();
  const inspectActionLabel =
    providedInspectActionLabel === undefined
      ? m.ui_controls_open_detail({}, { locale })
      : providedInspectActionLabel;
  const { span } = item;
  const waitsOn = item.preds.map(id => allById.get(id)).filter((x): x is PlacedCriticalSpan => !!x);
  const unblocks = item.succs
    .map(id => allById.get(id))
    .filter((x): x is PlacedCriticalSpan => !!x);

  return (
    <div
      className="flex flex-col gap-2 rounded-lg border border-line bg-canvas-soft p-3.5 text-meta text-fg"
      data-slot="critical-path-inspector"
      role="status"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1.5">
          <StateGlyph
            size="sm"
            state={STATUS_TO_GLYPH[span.status]}
            still={span.status !== "running"}
          />
          {span.code ? (
            <span className="font-mono text-mono-id font-medium text-fg-strong">{span.code}</span>
          ) : null}
          <span className="font-medium text-fg-strong">{span.label}</span>
          <span className="text-subtle">· {STATUS_WORD[span.status]({}, { locale })}</span>
          {!span.estimatedSlot ? (
            <span className="text-subtle tabular-nums">
              · {formatCompactDuration(span.durationMs, locale)}
            </span>
          ) : null}
          <span className="text-subtle">
            ·{" "}
            {item.isCritical
              ? m.ui_controls_critical_path_2({}, { locale })
              : m.ui_controls_slack(
                  { compactDuration: formatCompactDuration(item.slackMs, locale) },
                  { locale }
                )}
          </span>
        </div>
        <Button
          aria-label={m.ui_controls_close_path_detail({}, { locale })}
          className="shrink-0"
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" className="size-3" />
        </Button>
      </div>

      {span.detail ? <p className="m-0 leading-snug text-muted-foreground">{span.detail}</p> : null}

      <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-micro text-subtle">
          {span.ownerName ? (
            <span className="inline-flex items-center gap-1 text-fg-2">
              {span.owner}
              <span>{span.ownerName}</span>
            </span>
          ) : null}

          {waitsOn.length > 0 ? (
            <span className="inline-flex flex-wrap items-center gap-1">
              <span>{m.ui_controls_waits_on({}, { locale })}</span>
              {waitsOn.map(dep => (
                <button
                  className="rounded-xs bg-surface-2 px-1 py-0.5 font-mono text-mono-id text-fg hover:bg-selected focus-visible:shadow-focus-ring focus-visible:outline-none"
                  key={dep.span.id}
                  onClick={() => onSelectSpan(dep.span.id)}
                  type="button"
                >
                  {dep.span.code ?? dep.span.label}
                </button>
              ))}
            </span>
          ) : null}

          {unblocks.length > 0 ? (
            <span className="inline-flex flex-wrap items-center gap-1">
              <span>{m.ui_controls_unblocks({}, { locale })}</span>
              {unblocks.map(next => (
                <button
                  className="rounded-xs bg-surface-2 px-1 py-0.5 font-mono text-mono-id text-fg hover:bg-selected focus-visible:shadow-focus-ring focus-visible:outline-none"
                  key={next.span.id}
                  onClick={() => onSelectSpan(next.span.id)}
                  type="button"
                >
                  {next.span.code ?? next.span.label}
                </button>
              ))}
            </span>
          ) : null}
        </div>

        {onInspectAction ? (
          <Button
            className="ml-auto shrink-0"
            onClick={() => onInspectAction(span.id)}
            size="xs"
            type="button"
            variant="quiet"
          >
            <span>{inspectActionLabel}</span>
            <ArrowRight aria-hidden="true" className="size-3" />
          </Button>
        ) : null}
      </div>
    </div>
  );
}
