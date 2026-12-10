/**
 * Plot layers for `TrendChart`: axes, guides, bars, lines, and the point overlays.
 * Each layer is a pure view over the geometry computed in `./trend-chart-model`.
 */
import type { KeyboardEvent, PointerEvent, ReactNode, Ref } from "react";

import { cn } from "@compozy/ui";

import type { ChartSeries } from "../types";
import type { ChartGeometry, SeriesPathShapes } from "./chart-helpers";
import { TrendHoverMarker, TrendLimitLine } from "./trend-chart-overlays";
import { axisPointsFor, barSpec, xTickTranslateClass, type TrendLimit } from "./trend-chart-model";

export function TrendYAxis({
  geo,
  axisFmt,
  plotHeight,
}: {
  geo: ChartGeometry;
  axisFmt: (n: number) => string;
  plotHeight: number;
}) {
  return (
    <div
      aria-hidden="true"
      className="-my-2 flex min-w-0 flex-col justify-between text-right text-transcript-caption leading-4 text-subtle"
      style={{ height: plotHeight + 16 }}
    >
      {!geo.empty ? (
        <>
          <span className="whitespace-nowrap">{axisFmt(geo.max)}</span>
          <span className="whitespace-nowrap">{axisFmt((geo.max + geo.min) / 2)}</span>
          <span className="whitespace-nowrap">{axisFmt(geo.min)}</span>
        </>
      ) : null}
    </div>
  );
}

function GridLines() {
  return (
    <>
      <span
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 top-0 border-t border-viz-grid"
      />
      <span
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 top-1/2 border-t border-viz-grid"
      />
      <span
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 top-full border-t border-viz-grid"
      />
    </>
  );
}

/** Grid lines, the zero baseline for mixed-sign data, and the optional limit line. */
export function TrendGuides({
  spark,
  axes,
  geo,
  limit,
  limitY,
  overColor,
}: {
  spark: boolean;
  /** At least one axis is visible. */
  axes: boolean;
  geo: ChartGeometry;
  limit?: TrendLimit;
  limitY: number | null;
  overColor: string;
}) {
  const grid = !spark && axes;
  const zeroLine = !spark && geo.min < 0 && geo.max > 0;
  return (
    <>
      {grid ? <GridLines /> : null}
      {zeroLine ? (
        <span
          aria-hidden="true"
          className="pointer-events-none absolute inset-x-0 border-t border-line-strong"
          style={{ top: `${geo.zero}%` }}
        />
      ) : null}
      {limitY !== null && limit ? (
        <TrendLimitLine label={limit.label} limitY={limitY} overColor={overColor} />
      ) : null}
    </>
  );
}

interface TrendBarsProps {
  geo: ChartGeometry;
  vals: readonly (readonly (number | null)[])[];
  series: readonly ChartSeries[];
  colors: readonly string[];
  limit?: TrendLimit;
  limitY: number | null;
  overColor: string;
  active: number | null;
  slot: number;
  barW: string;
}

function TrendBar({
  k,
  i,
  y,
  dim,
  ...props
}: Omit<TrendBarsProps, "active"> & { k: number; i: number; y: number; dim: boolean }) {
  const { geo, vals, series, colors, limit, limitY, overColor, slot, barW } = props;
  const previous = Boolean(series[k]?.previous);
  const spec = barSpec({
    y,
    rawValue: vals[k]?.[i],
    geo,
    limit,
    limitY,
    previous,
    color: colors[k]!,
    overColor,
  });
  return (
    <span
      className={cn(
        "absolute min-h-[2px] transition-opacity duration-150",
        spec.isNeg ? "rounded-b-[3px] rounded-t-[1px]" : "rounded-t-[3px] rounded-b-[1px]",
        previous && (dim ? "opacity-15" : "opacity-35"),
        !previous && dim && "opacity-35"
      )}
      style={{
        left: `calc(${(i + 0.5) * slot}% + ${k - series.length / 2} * ${barW} + 1px)`,
        width: `calc(${barW} - 2px)`,
        top: `${spec.topPct}%`,
        height: `${spec.heightPct}%`,
        background: spec.background,
      }}
    />
  );
}

function TrendBars({ active, ...props }: TrendBarsProps) {
  return (
    <div aria-hidden="true" className="absolute inset-0">
      {props.geo.ys.map((ys, k) =>
        ys.map((y, i) =>
          y === null ? null : (
            <TrendBar
              dim={active !== null && active !== i}
              i={i}
              k={k}
              key={`${k}-${i}`}
              y={y}
              {...props}
            />
          )
        )
      )}
    </div>
  );
}

function TrendLines({
  series,
  shapes,
  colors,
  uid,
  filled,
  spark,
}: {
  series: readonly ChartSeries[];
  shapes: readonly SeriesPathShapes[];
  colors: readonly string[];
  uid: string;
  filled: boolean;
  spark: boolean;
}) {
  return (
    <svg
      aria-hidden="true"
      className="absolute inset-0 size-full overflow-visible"
      preserveAspectRatio="none"
      viewBox="0 0 100 100"
    >
      {filled ? (
        <defs>
          {series.map((_, k) => (
            <linearGradient id={`${uid}-f${k}`} key={k} x1="0" x2="0" y1="0" y2="1">
              <stop offset="0" stopColor={colors[k]} stopOpacity={spark ? 0.14 : 0.16} />
              <stop offset="1" stopColor={colors[k]} stopOpacity="0" />
            </linearGradient>
          ))}
        </defs>
      ) : null}
      {filled
        ? series.map((s, k) =>
            s.previous ? null : (
              <path
                d={shapes[k]?.area ?? ""}
                fill={`url(#${uid}-f${k})`}
                key={`a-${k}`}
                stroke="none"
              />
            )
          )
        : null}
      {series.map((s, k) => (
        <path
          d={shapes[k]?.line ?? ""}
          fill="none"
          key={`l-${k}`}
          stroke={colors[k]}
          strokeDasharray={s.previous ? "3 3" : undefined}
          strokeLinecap="round"
          strokeLinejoin="round"
          strokeWidth={s.previous ? 1.25 : 1.5}
          vectorEffect="non-scaling-stroke"
        />
      ))}
    </svg>
  );
}

/** Isolated points (runs of one value) and the hover marker for line and area charts. */
function TrendPointOverlays({
  shapes,
  colors,
  series,
  ys,
  active,
  cur,
  spark,
  xPercent,
}: {
  shapes: readonly SeriesPathShapes[];
  colors: readonly string[];
  series: readonly ChartSeries[];
  ys: ChartGeometry["ys"];
  active: boolean;
  cur: number;
  spark: boolean;
  xPercent: number;
}) {
  return (
    <>
      {shapes.flatMap((shape, k) =>
        shape.lone.map(([px, py]) => (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute -mt-[3px] -ml-[3px] size-1.5 rounded-full ring-2 ring-card"
            key={`p-${k}-${px}`}
            style={{ left: `${px}%`, top: `${py}%`, background: colors[k] }}
          />
        ))
      )}
      <TrendHoverMarker
        active={active}
        colors={colors}
        cur={cur}
        series={series}
        spark={spark}
        xPercent={xPercent}
        ys={ys}
      />
    </>
  );
}

export function TrendXAxis({
  labels,
  bars,
  xOf,
  className,
}: {
  labels: readonly string[];
  bars: boolean;
  xOf: (i: number) => number;
  className?: string;
}) {
  const count = labels.length;
  return (
    <div
      aria-hidden="true"
      className={cn(
        "relative h-4 min-w-0 text-transcript-caption leading-4 text-subtle",
        className
      )}
    >
      {axisPointsFor(count).map(i => (
        <span
          className={cn(
            "absolute top-0 max-w-[38%] truncate whitespace-nowrap",
            xTickTranslateClass(i, count, bars),
            i !== 0 && i !== count - 1 && "hidden @[320px]/chart:inline"
          )}
          key={i}
          style={{ left: `${xOf(i)}%` }}
        >
          {labels[i]}
        </span>
      ))}
    </div>
  );
}

type TrendLinesProps = Parameters<typeof TrendLines>[0];
type TrendPointOverlaysProps = Parameters<typeof TrendPointOverlays>[0];

/** Plot body: the empty notice, the bars, or the lines with their point overlays. */
export function TrendBody({
  empty,
  bars,
  emptyText,
  barProps,
  lineProps,
  overlayProps,
}: {
  empty: boolean;
  bars: boolean;
  emptyText: string;
  barProps: TrendBarsProps;
  lineProps: TrendLinesProps;
  overlayProps: TrendPointOverlaysProps;
}) {
  if (empty) {
    return (
      <p className="absolute top-1/2 left-1/2 m-0 max-w-full -translate-x-1/2 -translate-y-1/2 truncate bg-card px-2.5 text-center text-meta text-subtle">
        {emptyText}
      </p>
    );
  }
  if (bars) return <TrendBars {...barProps} />;
  return (
    <>
      <TrendLines {...lineProps} />
      <TrendPointOverlays {...overlayProps} />
    </>
  );
}

/** Focusable plot area: pointer and arrow keys pick the inspected point. */
export function TrendPlotSurface({
  empty,
  label,
  emptyText,
  height,
  onKeyDown,
  onPointer,
  onLeave,
  ref,
  children,
}: {
  empty: boolean;
  label: string;
  emptyText: string;
  height: number;
  onKeyDown: (e: KeyboardEvent<HTMLDivElement>) => void;
  onPointer: (e: PointerEvent<HTMLDivElement>) => void;
  onLeave: () => void;
  ref: Ref<HTMLDivElement>;
  children: ReactNode;
}) {
  return (
    <div
      aria-label={`${label} — ${empty ? emptyText : "use left and right arrow keys to inspect points"}`}
      className={cn(
        "relative min-w-0 touch-pan-y rounded-xs outline-none focus-visible:shadow-focus-ring",
        empty ? "cursor-default" : "cursor-crosshair"
      )}
      onBlur={onLeave}
      onKeyDown={onKeyDown}
      onPointerDown={onPointer}
      onPointerLeave={e => e.pointerType === "mouse" && onLeave()}
      onPointerMove={onPointer}
      ref={ref}
      role="group"
      style={{ height }}
      tabIndex={empty ? undefined : 0}
    >
      {children}
    </div>
  );
}
