"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { cn } from "../../lib/utils";
import {
  formatSharePercent,
  resolveSegmentTone,
  type TickAllocationResult,
  type TickMeterSegment,
  type TickMeterTone,
} from "./tick-meter-math";

const TONE_BAR_ACCENT_CLASS: Record<TickMeterTone, string> = {
  strong: "bg-fg-2",
  mid: "bg-indicator",
  soft: "bg-viz-bar",
  attention: "bg-attn",
  destructive: "bg-destructive",
};

function TickMeterStateMark({ state }: { state: TickAllocationResult["state"] }) {
  const locale = useLocale();
  if (state === "limit") {
    return (
      <span className="font-medium text-destructive" data-slot="tick-meter-limit-reached">
        {m.ui_controls_limit_reached({}, { locale })}
      </span>
    );
  }
  if (state === "warn") {
    return (
      <span
        aria-hidden="true"
        className="size-1.5 shrink-0 self-center rounded-pill bg-attn"
        data-slot="tick-meter-warn-dot"
      />
    );
  }
  return null;
}

/** Heading row of a complete meter: title, state mark, total, limit, share and note. */
export function TickMeterHeader({
  title,
  headerAccessory,
  state,
  totalLabel,
  limitLabel,
  pct,
  summaryNote,
}: {
  title?: string;
  headerAccessory?: ReactNode;
  state: TickAllocationResult["state"];
  totalLabel: string;
  limitLabel?: string;
  pct: number | null;
  summaryNote?: string;
}) {
  const locale = useLocale();
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
      <div className="flex min-w-0 items-center gap-1">
        {title ? (
          <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
        ) : null}
        {headerAccessory}
      </div>
      <div className="ml-auto flex items-baseline gap-1.5 text-meta tabular-nums">
        <TickMeterStateMark state={state} />
        <span className="font-medium text-fg-strong">{totalLabel}</span>
        {limitLabel ? (
          <span className="text-muted-foreground">
            {m.ui_controls_of({}, { locale })} {limitLabel}
          </span>
        ) : null}
        {pct !== null ? <span className="text-subtle">({pct}%)</span> : null}
        {summaryNote ? <span className="text-subtle">· {summaryNote}</span> : null}
      </div>
    </div>
  );
}

/** Breakdown list: hover and focus preview one part, a click pins it until the next click. */
export function TickMeterLegend({
  ariaLabel,
  segments,
  usedTotal,
  focusedId,
  pinnedId,
  onPreview,
  onTogglePin,
}: {
  ariaLabel: string;
  segments: readonly TickMeterSegment[];
  usedTotal: number;
  focusedId: string | null;
  pinnedId: string | null;
  onPreview: (id: string | null) => void;
  onTogglePin: (id: string) => void;
}) {
  const locale = useLocale();
  return (
    <ul
      aria-label={m.ui_controls_meter_parts({ ariaLabel }, { locale })}
      className="m-0 grid list-none grid-cols-2 gap-x-3 gap-y-1.5 p-0 @min-[26rem]/tick-meter:flex @min-[26rem]/tick-meter:flex-wrap @min-[26rem]/tick-meter:gap-x-4"
    >
      {segments.map((segment, index) => {
        const tone = resolveSegmentTone(segment, index);
        const active = focusedId === segment.id;
        const pinned = pinnedId === segment.id;
        const dimmed = focusedId !== null && !active;
        const share = formatSharePercent(segment.value, usedTotal);
        return (
          <li className="min-w-0" key={segment.id}>
            <button
              aria-pressed={pinned}
              className={cn(
                "group relative flex w-full min-w-0 flex-col pl-2.5 text-left outline-none",
                "rounded-xs transition-colors duration-fast ease-out focus-visible:shadow-focus-ring",
                dimmed ? "text-subtle" : "text-fg"
              )}
              onBlur={() => onPreview(null)}
              onClick={() => onTogglePin(segment.id)}
              onFocus={() => onPreview(segment.id)}
              onMouseEnter={() => onPreview(segment.id)}
              onMouseLeave={() => onPreview(null)}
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
                  className={cn("font-medium", dimmed ? "text-muted-foreground" : "text-fg-strong")}
                >
                  {segment.formatted ?? segment.value.toLocaleString(locale)}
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
  );
}
