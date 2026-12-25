"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { useReducedMotionConfig } from "motion/react";
import { useState, type CSSProperties, type ReactNode } from "react";

import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import {
  computeTickAllocation,
  safeNonNegative,
  type TickAllocationResult,
  type TickMeterSegment,
  type TickMeterTone,
} from "./tick-meter-math";
import { TickMeterHeader, TickMeterLegend } from "./tick-meter-parts";

export type { TickMeterSegment, TickMeterTone } from "./tick-meter-math";

export interface TickMeterProps {
  /** Optional sentence-case heading above the meter. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  /** Ordered breakdown parts that fill the tick strip. */
  segments: readonly TickMeterSegment[];
  /** Formatted total label (for example `"1.14M"`). */
  totalLabel: string;
  /** Optional budget limit in the same numeric unit as segment values. */
  limit?: number | null;
  /** Formatted limit label (for example `"1.50M"`). */
  limitLabel?: string;
  /** Secondary summary after the total (for example `"$13.80"`). */
  summaryNote?: string;
  /** False when one or more sources lack usage data: shows `"partial"` and draws no bar. */
  complete?: boolean;
  /** Missing source names shown in the `"partial"` tooltip. */
  missingSources?: readonly string[];
  /** Number of ticks across the strip (default 48, clamped 12 to 120). */
  ticks?: number;
  /** Threshold share (0 to 1) for the warning amber dot (default 0.8). */
  warnAt?: number;
  /** Animates the trailing active tick gently while work runs. */
  live?: boolean;
  /** Accessible label describing the meter. */
  ariaLabel?: string;
  className?: string;
}

const TONE_FILL_CLASS: Record<TickMeterTone | "empty", string> = {
  strong: "bg-fg-2",
  mid: "bg-indicator",
  soft: "bg-viz-bar",
  attention: "bg-attn",
  destructive: "bg-destructive",
  empty: "bg-surface-2",
};

function usagePercent(allocation: TickAllocationResult): number | null {
  if (allocation.ratio === null) return null;
  return Math.min(999, Math.round(allocation.ratio * 100));
}

function limitLinePercent(allocation: TickAllocationResult): number | null {
  if (allocation.limitTickIndex === null) return null;
  return (allocation.limitTickIndex / allocation.slots.length) * 100;
}

function PartialUsageReadout({
  title,
  headerAccessory,
  totalLabel,
  summaryNote,
  missingSources,
}: {
  title?: string;
  headerAccessory?: ReactNode;
  totalLabel: string;
  summaryNote?: string;
  missingSources?: readonly string[];
}) {
  const locale = useLocale();
  const missingText =
    missingSources && missingSources.length > 0
      ? m.ui_controls_usage_not_reported_by_budget_bar_stays_hidden(
          { names: missingSources.join(", ") },
          { locale }
        )
      : m.ui_controls_usage_is_not_reported_by_every_source_budget({}, { locale });
  return (
    <div className="flex items-center justify-between gap-2">
      <div className="flex min-w-0 items-center gap-1">
        {title ? (
          <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
        ) : null}
        {headerAccessory}
      </div>
      <div className="ml-auto flex items-baseline gap-1.5 text-meta tabular-nums">
        <span className="font-medium text-fg-strong">{totalLabel}</span>
        {summaryNote ? <span className="text-muted-foreground">· {summaryNote}</span> : null}
        <Tooltip>
          <TooltipTrigger
            render={
              <button
                className="cursor-default rounded-xs px-0.5 text-micro text-subtle underline decoration-line-strong decoration-dotted underline-offset-3 focus-visible:shadow-focus-ring focus-visible:outline-none"
                data-slot="tick-meter-partial"
                type="button"
              />
            }
          >
            {m.ui_controls_partial({}, { locale })}
          </TooltipTrigger>
          <TooltipContent className="max-w-64 whitespace-normal">{missingText}</TooltipContent>
        </Tooltip>
      </div>
    </div>
  );
}

/**
 * Proportional tick strip and breakdown ported from AffectUI `agent-time-split-clean.tsx`
 * and `usage-meter-clean.tsx`. Hovering or focusing a breakdown part isolates its ticks;
 * incomplete data renders `"partial"` without drawing a misleading bar.
 */
export function TickMeter({
  title,
  headerAccessory,
  segments,
  totalLabel,
  limit = null,
  limitLabel,
  summaryNote,
  complete = true,
  missingSources,
  ticks = 48,
  warnAt = 0.8,
  live = false,
  ariaLabel: providedAriaLabel,
  className,
}: TickMeterProps) {
  const locale = useLocale();
  const ariaLabel =
    providedAriaLabel === undefined
      ? m.ui_controls_usage_breakdown({}, { locale })
      : providedAriaLabel;
  // Hover and focus preview one part. A click pins it until the next click.
  const [previewId, setPreviewId] = useState<string | null>(null);
  const [pinnedId, setPinnedId] = useState<string | null>(null);
  const reduced = useReducedMotionConfig() === true;

  if (!complete) {
    return (
      <section
        aria-label={ariaLabel}
        className={cn("@container/tick-meter flex min-w-0 flex-col gap-1.5", className)}
        data-slot="tick-meter"
        data-state="partial"
      >
        <PartialUsageReadout
          headerAccessory={headerAccessory}
          missingSources={missingSources}
          summaryNote={summaryNote}
          title={title}
          totalLabel={totalLabel}
        />
      </section>
    );
  }

  const allocation = computeTickAllocation(segments, ticks, limit, warnAt, live && !reduced);
  const visibleSegments = segments.filter(seg => safeNonNegative(seg.value) > 0);
  // A live update can drop the pinned or previewed part. Its saved ID then selects nothing.
  const isVisibleId = (id: string | null) =>
    id !== null && visibleSegments.some(seg => seg.id === id);
  const activePinnedId = isVisibleId(pinnedId) ? pinnedId : null;
  const focusedId = (isVisibleId(previewId) ? previewId : null) ?? activePinnedId;
  const limitPct = limitLinePercent(allocation);

  return (
    <section
      aria-label={ariaLabel}
      className={cn("@container/tick-meter flex min-w-0 flex-col gap-2.5", className)}
      data-slot="tick-meter"
      data-state={allocation.state}
    >
      <TickMeterHeader
        headerAccessory={headerAccessory}
        limitLabel={limitLabel}
        pct={usagePercent(allocation)}
        state={allocation.state}
        summaryNote={summaryNote}
        title={title}
        totalLabel={totalLabel}
      />

      {limit !== null && limit > 0 ? (
        <meter
          aria-label={ariaLabel}
          className="sr-only"
          max={limit}
          min={0}
          value={Math.min(allocation.usedTotal, limit)}
        />
      ) : null}

      <div
        aria-hidden="true"
        className="relative grid h-4.5 w-full gap-0.5"
        data-slot="tick-meter-strip"
        style={
          {
            gridTemplateColumns: `repeat(${allocation.slots.length}, minmax(0, 1fr))`,
          } as CSSProperties
        }
      >
        {allocation.slots.map(slot => {
          const mutedByFilter = focusedId !== null && slot.segmentId !== focusedId;
          const fillClass = slot.overLimit
            ? "bg-destructive"
            : mutedByFilter
              ? "bg-surface-2"
              : TONE_FILL_CLASS[slot.tone];
          return (
            <span
              className={cn(
                "h-full rounded-xxs transition-colors duration-fast ease-out motion-reduce:transition-none",
                fillClass,
                slot.isLiveEdge && !mutedByFilter && "animate-pulse motion-reduce:animate-none"
              )}
              data-muted={mutedByFilter ? "true" : undefined}
              data-over={slot.overLimit ? "true" : undefined}
              data-segment={slot.segmentId ?? undefined}
              key={slot.key}
            />
          );
        })}
        {limitPct !== null && limitPct < 99.5 ? (
          <span
            className="pointer-events-none absolute -inset-y-0.5 w-0.5 bg-destructive"
            data-slot="tick-meter-limit-line"
            style={{ left: `${limitPct}%` }}
          />
        ) : null}
      </div>

      {visibleSegments.length > 0 ? (
        <TickMeterLegend
          ariaLabel={ariaLabel}
          focusedId={focusedId}
          onPreview={setPreviewId}
          onTogglePin={id => setPinnedId(prev => (prev === id ? null : id))}
          pinnedId={activePinnedId}
          segments={visibleSegments}
          usedTotal={allocation.usedTotal}
        />
      ) : null}
    </section>
  );
}
