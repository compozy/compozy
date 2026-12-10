"use client";

import { useReducedMotionConfig } from "motion/react";
import { useState, type CSSProperties, type ReactNode } from "react";

import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import {
  computeTickAllocation,
  formatSharePercent,
  resolveSegmentTone,
  safeNonNegative,
  type TickMeterSegment,
  type TickMeterTone,
} from "./tick-meter-math";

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

const TONE_BAR_ACCENT_CLASS: Record<TickMeterTone, string> = {
  strong: "bg-fg-2",
  mid: "bg-indicator",
  soft: "bg-viz-bar",
  attention: "bg-attn",
  destructive: "bg-destructive",
};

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
  const missingText =
    missingSources && missingSources.length > 0
      ? `Usage not reported by ${missingSources.join(", ")}. Budget bar stays hidden until all sources report.`
      : "Usage is not reported by every source. Budget bar stays hidden.";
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
            partial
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
  ariaLabel = "Usage breakdown",
  className,
}: TickMeterProps) {
  // Hover and focus preview one part. A click pins it until the next click.
  const [previewId, setPreviewId] = useState<string | null>(null);
  const [pinnedId, setPinnedId] = useState<string | null>(null);
  const focusedId = previewId ?? pinnedId;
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
  const pct = allocation.ratio !== null ? Math.min(999, Math.round(allocation.ratio * 100)) : null;
  const visibleSegments = segments.filter(seg => safeNonNegative(seg.value) > 0);
  const limitPct =
    allocation.limitTickIndex !== null
      ? (allocation.limitTickIndex / allocation.slots.length) * 100
      : null;

  return (
    <section
      aria-label={ariaLabel}
      className={cn("@container/tick-meter flex min-w-0 flex-col gap-2.5", className)}
      data-slot="tick-meter"
      data-state={allocation.state}
    >
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
        <div className="flex min-w-0 items-center gap-1">
          {title ? (
            <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
          ) : null}
          {headerAccessory}
        </div>
        <div className="ml-auto flex items-baseline gap-1.5 text-meta tabular-nums">
          {allocation.state === "limit" ? (
            <span className="font-medium text-destructive" data-slot="tick-meter-limit-reached">
              Limit reached
            </span>
          ) : allocation.state === "warn" ? (
            <span
              aria-hidden="true"
              className="size-1.5 shrink-0 self-center rounded-pill bg-attn"
              data-slot="tick-meter-warn-dot"
            />
          ) : null}
          <span className="font-medium text-fg-strong">{totalLabel}</span>
          {limitLabel ? <span className="text-muted-foreground">of {limitLabel}</span> : null}
          {pct !== null ? <span className="text-subtle">({pct}%)</span> : null}
          {summaryNote ? <span className="text-subtle">· {summaryNote}</span> : null}
        </div>
      </div>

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
        <ul
          aria-label={`${ariaLabel} parts`}
          className="m-0 grid list-none grid-cols-2 gap-x-3 gap-y-1.5 p-0 @min-[26rem]/tick-meter:flex @min-[26rem]/tick-meter:flex-wrap @min-[26rem]/tick-meter:gap-x-4"
        >
          {visibleSegments.map((segment, index) => {
            const tone = resolveSegmentTone(segment, index);
            const active = focusedId === segment.id;
            const pinned = pinnedId === segment.id;
            const dimmed = focusedId !== null && !active;
            const share = formatSharePercent(segment.value, allocation.usedTotal);
            return (
              <li className="min-w-0" key={segment.id}>
                <button
                  aria-pressed={pinned}
                  className={cn(
                    "group relative flex w-full min-w-0 flex-col pl-2.5 text-left outline-none",
                    "rounded-xs transition-colors duration-fast ease-out focus-visible:shadow-focus-ring",
                    dimmed ? "text-subtle" : "text-fg"
                  )}
                  onBlur={() => setPreviewId(null)}
                  onClick={() => setPinnedId(prev => (prev === segment.id ? null : segment.id))}
                  onFocus={() => setPreviewId(segment.id)}
                  onMouseEnter={() => setPreviewId(segment.id)}
                  onMouseLeave={() => setPreviewId(null)}
                  type="button"
                >
                  <span
                    aria-hidden="true"
                    className={cn(
                      "absolute top-0.5 bottom-0.5 left-0 w-0.5 rounded-pill transition-colors duration-fast",
                      dimmed ? "bg-line" : TONE_BAR_ACCENT_CLASS[tone]
                    )}
                  />
                  <span className="flex items-baseline gap-1 text-micro tabular-nums">
                    <span
                      className={cn(
                        "font-medium",
                        dimmed ? "text-muted-foreground" : "text-fg-strong"
                      )}
                    >
                      {segment.formatted ?? segment.value.toLocaleString("en-US")}
                    </span>
                    <span className="text-subtle">{share}</span>
                  </span>
                  <span className="truncate text-micro text-muted-foreground">
                    {segment.label}
                    {segment.secondary ? ` · ${segment.secondary}` : ""}
                  </span>
                </button>
              </li>
            );
          })}
        </ul>
      ) : null}
    </section>
  );
}
