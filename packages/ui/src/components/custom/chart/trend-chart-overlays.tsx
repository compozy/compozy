import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * Overlays for `TrendChart`: the limit reference line, the hairline hover guide with ringed
 * points, the end labels beside the plot, and the clamped tooltip (popover, or a dark tag for
 * sparklines).
 */
import type { RefObject } from "react";

import { cn } from "../../../lib/utils";
import type { ChartLimit, PlotSeries } from "./chart-types";
import type { TooltipSeriesRow, TrendEndLabel } from "./trend-chart-model";

/** The dashed reference. Its name stands beside the plot, in `TrendEndLabels`. */
export function TrendLimitLine({ limitY }: { limitY: number }) {
  return (
    <span
      aria-hidden="true"
      className="pointer-events-none absolute inset-x-0 z-10 border-t border-dashed border-warning/65"
      data-slot="chart-limit"
      style={{ top: `${limitY}%` }}
    />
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
  series: readonly PlotSeries[];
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
      {spark ? null : (
        <span
          className="absolute -top-1 bottom-0 -ml-[0.5px] w-0 border-l border-line-strong transition-[left] duration-100 ease-out"
          style={{ left: `${xPercent}%` }}
        />
      )}
      {series.map((entry, k) => {
        const py = ys[k]?.[cur];
        if (py === null || py === undefined) return null;
        const small = spark || entry.previous;
        return (
          <span
            className={cn(
              "absolute rounded-full ring-2 ring-card transition-[left,top] duration-100 ease-out",
              small ? "-mt-[3px] -ml-[3px] size-1.5" : "-mt-1 -ml-1 size-2"
            )}
            key={entry.key}
            style={{ left: `${xPercent}%`, top: `${py}%`, background: colors[k] }}
          />
        );
      })}
    </div>
  );
}

const END_LABEL_CLASS: Record<TrendEndLabel["kind"], string> = {
  current: "truncate whitespace-nowrap text-muted-foreground",
  previous: "truncate whitespace-nowrap text-subtle",
  // The tooltip names every series but not always the limit, so a long limit gets a second line.
  // The gutter of a narrow chart is 64 px, and the name stays inside it.
  limit: "line-clamp-2 w-max max-w-14 wrap-anywhere text-warning @[360px]/chart:max-w-[72px]",
};

/** Names in the gutter on the right of the plot, so that no name covers the newest data. */
export function TrendEndLabels({ items }: { items: readonly TrendEndLabel[] }) {
  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute inset-y-0 left-full pl-2"
      data-slot="chart-end-labels"
    >
      {items.map(item => (
        <span
          className={cn(
            "absolute left-2 max-w-[72px] -translate-y-1/2 text-count leading-3.5 font-medium",
            END_LABEL_CLASS[item.kind]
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

interface TrendTooltipProps {
  tagged: boolean;
  active: boolean;
  flip: boolean;
  xPercent: number;
  leadY: number;
  head: string;
  rows: readonly TooltipSeriesRow[];
  lead: TooltipSeriesRow | undefined;
  limit?: ChartLimit;
  fmt: (n: number) => string;
  tipRef: RefObject<HTMLDivElement | null>;
}

function SparkTag({ active, flip, xPercent, leadY, head, lead, fmt, tipRef }: TrendTooltipProps) {
  return (
    <div
      aria-atomic="true"
      aria-live="polite"
      className={cn(
        "pointer-events-none absolute z-20 flex w-max max-w-full items-baseline gap-1.5 rounded-xs bg-fg-strong px-1.5 py-0.5 text-count leading-4 whitespace-nowrap text-canvas transition-[left,top,opacity] duration-150",
        active ? "opacity-100" : "opacity-0"
      )}
      ref={tipRef}
      role={active ? "status" : undefined}
      style={{
        left: `${xPercent}%`,
        top: `${leadY}%`,
        transform: `translate(calc(${flip ? "-100% - 8px" : "8px"} + var(--chart-tip-nudge, 0px)), -50%)`,
      }}
    >
      {active ? (
        <>
          {lead && lead.value !== null ? (
            <strong className="font-medium">{fmt(lead.value)}</strong>
          ) : null}
          {head ? <span className="truncate opacity-70">{head}</span> : null}
        </>
      ) : null}
    </div>
  );
}

export function TrendTooltip(props: TrendTooltipProps) {
  const locale = useLocale();
  const { tagged, active, flip, xPercent, head, rows, lead, limit, fmt, tipRef } = props;
  if (tagged) return <SparkTag {...props} />;
  const over =
    limit && lead && lead.value !== null && lead.value > limit.value
      ? lead.value - limit.value
      : null;

  return (
    <div
      aria-atomic="true"
      aria-live="polite"
      className={cn(
        "pointer-events-none absolute -top-2 z-20 w-max max-w-[min(300px,calc(100cqw-8px))] min-w-[min(148px,calc(100cqw-8px))] rounded-lg bg-popover px-2.5 py-2 shadow-pop transition-[left,opacity] duration-150",
        active ? "opacity-100" : "opacity-0"
      )}
      data-slot="chart-tooltip"
      ref={tipRef}
      role={active ? "status" : undefined}
      style={{
        left: `${xPercent}%`,
        transform: `translateX(calc(${flip ? "-100% - 14px" : "14px"} + var(--chart-tip-nudge, 0px)))`,
      }}
    >
      {active ? (
        <>
          <p className="m-0 wrap-anywhere text-meta font-medium text-fg-strong">{head}</p>
          <ul className="m-0 mt-1 grid list-none gap-0.5 border-t border-line-soft p-0 pt-1">
            {rows.map(row => (
              <li
                className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-2 text-transcript-caption leading-5 text-muted-foreground"
                key={row.key}
              >
                <span
                  className={cn(
                    "shrink-0",
                    row.previous ? "h-0 w-2 border-t-[1.5px] border-dashed" : "size-2 rounded-[2px]"
                  )}
                  style={row.previous ? { borderColor: row.color } : { background: row.color }}
                />
                <span className="min-w-0 wrap-anywhere">{row.label}</span>
                <span className="ps-2 font-medium text-fg tabular-nums">
                  {row.value === null ? "—" : fmt(row.value)}
                </span>
              </li>
            ))}
            {over !== null && limit ? (
              <li className="mt-0.5 flex items-center justify-between gap-3 border-t border-line-soft pt-1 text-transcript-caption font-medium text-warning">
                <span>
                  {m.ui_content_over({}, { locale })} {limit.label.toLowerCase()}
                </span>
                <span className="tabular-nums">+{fmt(over)}</span>
              </li>
            ) : null}
          </ul>
        </>
      ) : null}
    </div>
  );
}
