/**
 * Interactive overlays for `TrendChart`: hairline hover guide + ringed point markers,
 * direct end-of-line series labels, over-limit reference line, and clamped popover / sparkline tag.
 * Split from `trend-chart.tsx` so every file stays comfortably under 500 lines.
 */
import type { RefObject } from "react";

import { cn } from "@compozy/ui";

import type { ChartSeries } from "../types";

export interface DirectSeriesLabel {
  key: number;
  label: string;
  y: number;
  previous: boolean;
  color: string;
}

export interface TooltipSeriesRow {
  key: number;
  label: string;
  previous: boolean;
  color: string;
  value: number | null;
}

export function TrendLimitLine({
  limitY,
  label,
  overColor,
}: {
  limitY: number;
  label: string;
  overColor: string;
}) {
  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute inset-x-0 z-10 flex items-center"
      style={{ top: `${limitY}%` }}
    >
      <span
        className="w-full border-t border-dashed"
        style={{ borderColor: `color-mix(in srgb, ${overColor} 65%, transparent)` }}
      />
      <span className="absolute right-0 -translate-y-1/2 rounded-xxs bg-card/95 px-1.5 py-px text-count font-medium whitespace-nowrap text-warning shadow-hairline">
        {label}
      </span>
    </div>
  );
}

export function TrendHoverMarker({
  active,
  spark,
  xPercent,
  series,
  ys,
  cur,
  colors,
}: {
  active: boolean;
  spark: boolean;
  xPercent: number;
  series: readonly ChartSeries[];
  ys: readonly (readonly (number | null)[])[];
  cur: number;
  colors: readonly string[];
}) {
  return (
    <div
      aria-hidden="true"
      className={cn(
        "pointer-events-none absolute inset-0 transition-opacity duration-150",
        active ? "opacity-100" : "opacity-0"
      )}
    >
      {!spark ? (
        <span
          className="absolute -top-1 bottom-0 -ml-[0.5px] w-0 border-l border-line-strong transition-[left] duration-100 ease-out"
          style={{ left: `${xPercent}%` }}
        />
      ) : null}
      {series.map((s, k) => {
        const py = ys[k]?.[cur];
        if (py == null) return null;
        const small = spark || Boolean(s.previous);
        return (
          <span
            className={cn(
              "absolute rounded-full ring-2 ring-card transition-[left,top] duration-100 ease-out",
              small ? "-mt-[3px] -ml-[3px] size-1.5" : "-mt-1 -ml-1 size-2"
            )}
            key={k}
            style={{ left: `${xPercent}%`, top: `${py}%`, background: colors[k] }}
          />
        );
      })}
    </div>
  );
}

export function TrendDirectLabels({ items }: { items: readonly DirectSeriesLabel[] }) {
  return (
    <div aria-hidden="true" className="pointer-events-none absolute inset-y-0 left-full pl-2">
      {items.map(item => (
        <span
          className={cn(
            "absolute left-2 max-w-[72px] -translate-y-1/2 truncate text-count leading-3.5 font-medium whitespace-nowrap",
            item.previous ? "text-subtle" : "text-muted-foreground"
          )}
          key={item.key}
          style={{ top: `${item.y}%` }}
        >
          {item.label}
        </span>
      ))}
    </div>
  );
}

export function TrendTooltipOverlay({
  tagged,
  active,
  flip,
  xPercent,
  leadY,
  head,
  rows,
  lead,
  limit,
  fmt,
  tipRef,
}: {
  tagged: boolean;
  active: boolean;
  flip: boolean;
  xPercent: number;
  leadY: number;
  head: string;
  rows: readonly TooltipSeriesRow[];
  lead: TooltipSeriesRow | undefined;
  limit?: { value: number; label: string };
  fmt: (n: number) => string;
  tipRef: RefObject<HTMLDivElement | null>;
}) {
  if (tagged) {
    return (
      <div
        aria-live="polite"
        className={cn(
          "pointer-events-none absolute z-20 flex w-max max-w-full items-baseline gap-1.5 rounded-xs bg-fg-strong px-1.5 py-0.5 text-count leading-4 whitespace-nowrap text-canvas transition-[left,top,opacity] duration-150",
          active ? "opacity-100" : "opacity-0"
        )}
        ref={tipRef}
        role="status"
        style={{
          left: `${xPercent}%`,
          top: `${leadY}%`,
          transform: `translate(calc(${flip ? "-100% - 8px" : "8px"} + var(--chart-tip-nudge, 0px)), -50%)`,
        }}
      >
        {lead && lead.value !== null ? (
          <strong className="font-medium">{fmt(lead.value)}</strong>
        ) : null}
        {head ? <span className="truncate opacity-70">{head}</span> : null}
      </div>
    );
  }

  return (
    <div
      aria-live="polite"
      className={cn(
        "pointer-events-none absolute -top-2 z-20 w-max min-w-[148px] max-w-[min(300px,calc(100cqw-8px))] rounded-lg bg-popover px-2.5 py-2 shadow-pop transition-[left,opacity] duration-150",
        active ? "opacity-100" : "opacity-0"
      )}
      ref={tipRef}
      role="status"
      style={{
        left: `${xPercent}%`,
        transform: `translateX(calc(${flip ? "-100% - 14px" : "14px"} + var(--chart-tip-nudge, 0px)))`,
      }}
    >
      <p className="m-0 truncate text-meta font-medium text-fg-strong">{head}</p>
      <ul className="m-0 mt-1 grid list-none gap-0.5 border-t border-line-soft p-0 pt-1">
        {rows.map(r => (
          <li
            className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-2 text-transcript-caption leading-5 text-muted-foreground"
            key={r.key}
          >
            <span
              className={cn(
                "shrink-0",
                r.previous ? "h-0 w-2 border-t-[1.5px] border-dashed" : "size-2 rounded-[2px]"
              )}
              style={r.previous ? { borderColor: r.color } : { background: r.color }}
            />
            <span className="truncate">{r.label}</span>
            <span className="pl-2 font-medium text-fg tabular-nums">
              {r.value === null ? "—" : fmt(r.value)}
            </span>
          </li>
        ))}
        {limit && lead?.value !== null && lead?.value !== undefined && lead.value > limit.value ? (
          <li className="mt-0.5 flex items-center justify-between gap-3 border-t border-line-soft pt-1 text-transcript-caption font-medium text-warning">
            <span>Over {limit.label.toLowerCase()}</span>
            <span className="tabular-nums">+{fmt(lead.value - limit.value)}</span>
          </li>
        ) : null}
      </ul>
    </div>
  );
}
