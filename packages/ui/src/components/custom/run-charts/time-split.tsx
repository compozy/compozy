/**
 * Ported from the affectUI component "agent-time-split" (clean style).
 * Copyright of the original design: affectUI. Used with permission of the licence owner.
 */
"use client";

import * as m from "@compozy/i18n/messages/ui_run_charts";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";

import { Timer } from "../../../icons";
import { cn } from "../../../lib/utils";
import { computeTickAllocation } from "../tick-meter-math";
import { useRovingItems } from "./hooks/use-roving-items";
import { runChartColor, type RunChartColor } from "./shared/chart-color";
import { formatChartLength, formatChartShare } from "./shared/format";

export interface TimeSplitPart {
  id: string;
  label: string;
  /** Length in milliseconds. */
  value: number;
  color: RunChartColor;
}

export interface TimeSplitProps {
  /** Parts in reading order. The first one is the work. */
  parts: readonly TimeSplitPart[];
  title: string;
  /** The last tick of the first part pulses while the run is live. */
  live?: boolean;
  /** Replaces the default length format, for example to show hours only. */
  formatValue?: (ms: number) => string;
  /** Mark before the title. The default is a stopwatch. */
  icon?: ReactNode;
  className?: string;
}

const TICKS = 60;
/** More characters than this do not fit in the legend. Each part then shows its own name. */
const LEGEND_MAX_CHARS = 44;

/** Where a length of time went: the total, one tick strip, and the time and share of each part. */
export function TimeSplit({
  parts,
  title,
  live = false,
  formatValue,
  icon,
  className,
}: TimeSplitProps) {
  const locale = useLocale();
  const [picked, setPicked] = useState<string | null>(null);
  const { tabIndexFor, rovingProps } = useRovingItems(parts.length);
  const format = formatValue ?? ((ms: number) => formatChartLength(ms, locale));
  const { slots, usedTotal } = computeTickAllocation(parts, TICKS, null, 1, false);
  const colorOf = new Map(parts.map(part => [part.id, runChartColor(part.color)]));
  const working = slots.filter(slot => slot.segmentId !== null && slot.segmentId === parts[0]?.id);
  const liveKey = live ? working.at(-1)?.key : undefined;
  const crowded = parts.reduce((sum, part) => sum + part.label.length, 0) > LEGEND_MAX_CHARS;
  const total = usedTotal > 0 ? format(usedTotal) : m.ui_run_charts_split_empty({}, { locale });
  const faded = (id: string | null) => picked !== null && picked !== id;

  return (
    <section
      aria-label={title}
      className={cn("@container/time-split min-w-0 rounded-lg border border-line p-0.5", className)}
      data-slot="time-split"
    >
      <header className="flex h-12 min-w-0 items-center gap-2.5 px-3">
        <span
          aria-hidden="true"
          className="grid size-7 shrink-0 place-items-center rounded-md bg-card text-fg-2 shadow-card [&>svg]:size-4"
        >
          {icon ?? <Timer />}
        </span>
        <h3 className="m-0 min-w-0 truncate text-small-body font-medium text-fg-strong">{title}</h3>
      </header>
      <div className="flex min-h-37.5 min-w-0 flex-col justify-center gap-3 rounded-md bg-card px-3.5 py-4 shadow-card @min-[26.25rem]/time-split:px-4.5">
        <div className="flex min-w-0 items-center gap-3">
          <span className="min-w-0 truncate text-heading font-medium text-fg-strong tabular-nums">
            {total}
          </span>
          {crowded ? null : (
            <span
              aria-hidden="true"
              className="ml-auto hidden shrink-0 items-center gap-3.5 @min-[26.25rem]/time-split:flex"
            >
              {parts.map(part => (
                <span
                  className={cn(
                    "inline-flex items-center gap-1.5 text-meta whitespace-nowrap text-muted-foreground transition-opacity duration-base ease-out",
                    faded(part.id) && "opacity-40"
                  )}
                  key={part.id}
                >
                  <span
                    className="size-2 rounded-[2px]"
                    style={{ background: colorOf.get(part.id) }}
                  />
                  {part.label}
                </span>
              ))}
            </span>
          )}
        </div>
        <div
          aria-hidden="true"
          className="grid h-5 grid-cols-[repeat(60,minmax(0,1fr))] gap-0.5"
          data-slot="time-split-strip"
        >
          {slots.map(slot => (
            <span
              className={cn(
                "origin-bottom rounded-[1.5px] bg-line transition-[opacity,scale] duration-slow ease-out motion-safe:starting:scale-y-20 motion-safe:starting:opacity-0",
                faded(slot.segmentId) && "opacity-20",
                slot.key === liveKey && "animate-pulse motion-reduce:animate-none"
              )}
              key={slot.key}
              style={{
                background: slot.segmentId ? colorOf.get(slot.segmentId) : undefined,
              }}
            />
          ))}
        </div>
        <ul
          {...rovingProps}
          aria-label={m.ui_run_charts_split_total({ title, total }, { locale })}
          className="m-0 grid list-none grid-cols-2 gap-x-3 gap-y-2 p-0 @min-[26.25rem]/time-split:auto-cols-[minmax(0,1fr)] @min-[26.25rem]/time-split:grid-flow-col @min-[26.25rem]/time-split:grid-cols-none"
        >
          {parts.map((part, index) => {
            const share = formatChartShare(part.value, usedTotal, locale);
            const length = format(part.value);
            return (
              <li
                aria-label={m.ui_run_charts_split_part(
                  { label: part.label, length, share },
                  { locale }
                )}
                className={cn(
                  "relative flex min-w-0 cursor-default flex-col rounded-xs pl-2 transition-opacity duration-base ease-out outline-none focus-visible:shadow-focus-ring @min-[26.25rem]/time-split:pl-2.5",
                  faded(part.id) && "opacity-40"
                )}
                data-rove={index}
                key={part.id}
                onBlur={() => setPicked(null)}
                onFocus={() => setPicked(part.id)}
                onMouseEnter={() => setPicked(part.id)}
                onMouseLeave={() => setPicked(null)}
                tabIndex={tabIndexFor(index)}
              >
                <span
                  aria-hidden="true"
                  className="absolute inset-y-0.5 left-0 w-[1.5px] rounded-pill"
                  style={{ background: colorOf.get(part.id) }}
                />
                <span className="truncate text-small-body font-medium text-fg tabular-nums">
                  {length}
                </span>
                <span
                  className="line-clamp-2 text-micro/4 text-muted-foreground tabular-nums"
                  title={part.label}
                >
                  {share}
                  <span
                    className={cn(!crowded && "@min-[26.25rem]/time-split:hidden")}
                  >{` · ${part.label}`}</span>
                </span>
              </li>
            );
          })}
        </ul>
      </div>
    </section>
  );
}
