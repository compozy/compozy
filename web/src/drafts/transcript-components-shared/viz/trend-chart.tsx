/**
 * AffectUI `trend-chart-clean.tsx` + `token-budget-clean.tsx` limit-line port.
 *
 * Plain SVG (`viewBox="0 0 100 100"`, `preserveAspectRatio="none"`, `vectorEffect="non-scaling-stroke"`):
 * - Four variants: `line`, `area`, `bar`, `sparkline`.
 * - CompozyOS `tokens.css` §viz monochrome ink by default; dashed `--color-viz-other` for `previous`;
 *   signal tone only when a series explicitly carries that state or exceeds `limit`.
 * - Zero first-view draw/grow animation; overlays live in `./trend-chart-overlays`.
 */
import {
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type PointerEvent,
} from "react";

import { cn } from "@compozy/ui";

import type { ChartSeries, NumericFormat } from "../types";
import {
  buildSeriesShapes,
  computeTooltipNudge,
  computeTrendGeometry,
  limitToneColor,
  resolveSeriesColor,
} from "./chart-helpers";
import { formatMetricValue, isFiniteNumber, safeFormat } from "./format";
import {
  TrendDirectLabels,
  TrendHoverMarker,
  TrendLimitLine,
  TrendTooltipOverlay,
  type DirectSeriesLabel,
} from "./trend-chart-overlays";

export interface TrendChartProps {
  labels: readonly string[];
  tooltipLabels?: readonly string[];
  series: readonly ChartSeries[];
  variant?: "line" | "area" | "bar" | "sparkline";
  format?: NumericFormat;
  axisFormat?: NumericFormat;
  unit?: string;
  height?: number;
  axis?: boolean | "x";
  tooltip?: boolean;
  zero?: boolean;
  limit?: { value: number; label: string };
  label?: string;
  emptyText?: string;
  className?: string;
}

export function TrendChart({
  labels,
  tooltipLabels,
  series,
  variant = "line",
  format = "number",
  axisFormat,
  unit,
  height,
  axis,
  tooltip = true,
  zero = true,
  limit,
  label = "Chart",
  emptyText = "No data yet",
  className,
}: TrendChartProps) {
  const uid = useId().replace(/:/gu, "");
  const spark = variant === "sparkline";
  const bars = variant === "bar";
  const showY = axis === undefined ? !spark : axis === true;
  const showX = axis === undefined ? !spark : axis === true || axis === "x";
  const tagged = spark || (!showX && !showY);
  const count = labels.length;

  const fmt = (n: number) => safeFormat(v => formatMetricValue(v, format, { unit }), n);
  const axisFmt = (n: number) =>
    safeFormat(v => formatMetricValue(v, axisFormat ?? format, { compactAxis: true }), n);

  const vals = useMemo(
    () =>
      series.map(s =>
        Array.from({ length: count }, (_, i) =>
          isFiniteNumber(s.values?.[i]) ? (s.values[i] as number) : null
        )
      ),
    [series, count]
  );

  const colors = useMemo(() => {
    let idx = 0;
    return series.map(s => {
      const color = resolveSeriesColor(s, s.previous ? -1 : idx, variant);
      if (!s.previous) idx += 1;
      return color;
    });
  }, [series, variant]);

  const geo = useMemo(
    () => computeTrendGeometry({ values: vals, variant, zero, limitValue: limit?.value }),
    [vals, variant, zero, limit?.value]
  );

  const xOf = (i: number) =>
    bars
      ? ((i + 0.5) / Math.max(1, count)) * 100
      : count > 1
        ? (i / (count - 1)) * 100
        : 50;

  const shapes = useMemo(
    () => geo.ys.map(ys => buildSeriesShapes(ys, xOf, geo.zero)),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [geo, count, bars]
  );

  const [hover, setHover] = useState<number | null>(null);
  const [shownIndex, setShownIndex] = useState(0);
  const active = geo.empty ? null : hover;
  if (active !== null && active !== shownIndex) setShownIndex(active);
  const cur = Math.min(shownIndex, Math.max(0, count - 1));

  const clampIndex = (i: number | null) =>
    i == null || !isFiniteNumber(i) || count === 0
      ? null
      : Math.min(count - 1, Math.max(0, Math.round(i)));

  const indexAt = (e: PointerEvent<HTMLDivElement>) => {
    const box = e.currentTarget.getBoundingClientRect();
    const ratio = Math.min(1, Math.max(0, (e.clientX - box.left) / (box.width || 1)));
    return clampIndex(bars ? Math.min(count - 1, Math.floor(ratio * count)) : ratio * (count - 1));
  };

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (count === 0 || geo.empty) return;
    const from = active ?? (e.key === "ArrowLeft" ? count : -1);
    if (e.key === "ArrowRight") setHover(Math.min(count - 1, from + 1));
    else if (e.key === "ArrowLeft") setHover(Math.max(0, from - 1));
    else if (e.key === "Home") setHover(0);
    else if (e.key === "End") setHover(count - 1);
    else if (e.key === "Escape") setHover(null);
    else return;
    e.preventDefault();
  };

  const flip = xOf(cur) > 50;
  const rootRef = useRef<HTMLDivElement>(null);
  const plotRef = useRef<HTMLDivElement>(null);
  const tipRef = useRef<HTMLDivElement>(null);
  const [nudge, setNudge] = useState(0);

  useLayoutEffect(() => {
    const root = rootRef.current;
    const plot = plotRef.current;
    const tip = tipRef.current;
    if (!root || !plot || !tip || active === null) return;
    const next = computeTooltipNudge({
      rootRect: root.getBoundingClientRect(),
      plotRect: plot.getBoundingClientRect(),
      tipWidth: tip.offsetWidth,
      xPercent: xOf(cur),
      flip,
      gap: tagged ? 8 : 14,
      margin: tagged ? 0 : 4,
    });
    if (next !== nudge) setNudge(next);
  });

  const slot = 100 / Math.max(1, count);
  const group = slot * (count > 24 ? 0.72 : count > 12 ? 0.62 : 0.54);
  const each = group / Math.max(1, series.length);
  const barW = `min(${each}%, 28px)`;

  const limitY =
    !spark && limit && isFiniteNumber(limit.value) && geo.max !== geo.min
      ? Math.max(0, Math.min(100, ((geo.max - limit.value) / (geo.max - geo.min)) * 100))
      : null;
  const overColor = limitToneColor("warning");

  const directLabels = useMemo<DirectSeriesLabel[]>(() => {
    if (bars || spark || geo.empty || series.length < 2) return [];
    const items: DirectSeriesLabel[] = [];
    series.forEach((s, k) => {
      const ys = geo.ys[k] ?? [];
      for (let i = ys.length - 1; i >= 0; i -= 1) {
        if (ys[i] !== null) {
          items.push({
            key: k,
            label: s.label,
            y: ys[i]!,
            previous: Boolean(s.previous),
            color: colors[k]!,
          });
          break;
        }
      }
    });
    items.sort((a, b) => a.y - b.y);
    for (let i = 1; i < items.length; i += 1) {
      const prev = items[i - 1]!;
      const curr = items[i]!;
      if (curr.y - prev.y < 14) curr.y = Math.min(96, prev.y + 14);
    }
    return items;
  }, [bars, spark, geo.empty, geo.ys, series, colors]);

  const rows = series
    .map((s, k) => ({
      key: k,
      label: s.label,
      previous: Boolean(s.previous),
      color: colors[k]!,
      value: vals[k]?.[cur] ?? null,
    }))
    .sort((a, b) => Number(a.previous) - Number(b.previous) || (b.value ?? -Infinity) - (a.value ?? -Infinity));

  const lead = rows.find(r => !r.previous && r.value !== null) ?? rows.find(r => r.value !== null);
  const axisPoints = [0, Math.round(count / 2 - 0.5), count - 1].filter(
    (v, i, arr) => v >= 0 && arr.indexOf(v) === i
  );
  const head = (tooltipLabels ?? labels)[cur] ?? labels[cur] ?? "";
  const plotHeight = height ?? (spark ? 36 : 152);
  const hasEndLabels = directLabels.length > 0;

  return (
    <div
      className={cn(
        "@container/chart relative grid w-full min-w-0 select-none text-small-body text-fg tabular-nums",
        showY ? "grid-cols-[auto_minmax(0,1fr)] gap-x-2.5 gap-y-2" : "grid-cols-[minmax(0,1fr)] gap-y-2",
        className
      )}
      data-slot="transcript-trend-chart"
      data-variant={variant}
      ref={rootRef}
    >
      {showY ? (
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
      ) : null}

      <div className={cn("relative min-w-0", hasEndLabels && "pr-16 @[360px]/chart:pr-20")}>
        <div
          aria-label={
            geo.empty
              ? `${label} — ${emptyText}`
              : `${label} — use left and right arrow keys to inspect points`
          }
          className={cn(
            "relative min-w-0 touch-pan-y rounded-xs outline-none focus-visible:shadow-focus-ring",
            geo.empty ? "cursor-default" : "cursor-crosshair"
          )}
          onBlur={() => setHover(null)}
          onKeyDown={onKeyDown}
          onPointerDown={e => setHover(indexAt(e))}
          onPointerLeave={e => e.pointerType === "mouse" && setHover(null)}
          onPointerMove={e => setHover(indexAt(e))}
          ref={plotRef}
          role="group"
          style={{ height: plotHeight }}
          tabIndex={geo.empty ? undefined : 0}
        >
          {!spark && (showX || showY) ? (
            <>
              <span aria-hidden="true" className="pointer-events-none absolute inset-x-0 top-0 border-t border-viz-grid" />
              <span aria-hidden="true" className="pointer-events-none absolute inset-x-0 top-1/2 border-t border-viz-grid" />
              <span aria-hidden="true" className="pointer-events-none absolute inset-x-0 top-full border-t border-viz-grid" />
            </>
          ) : null}

          {!spark && geo.min < 0 && geo.max > 0 ? (
            <span
              aria-hidden="true"
              className="pointer-events-none absolute inset-x-0 border-t border-line-strong"
              style={{ top: `${geo.zero}%` }}
            />
          ) : null}

          {limitY !== null && limit ? (
            <TrendLimitLine label={limit.label} limitY={limitY} overColor={overColor} />
          ) : null}

          {geo.empty ? (
            <p className="absolute top-1/2 left-1/2 m-0 max-w-full -translate-x-1/2 -translate-y-1/2 truncate bg-card px-2.5 text-center text-meta text-subtle">
              {emptyText}
            </p>
          ) : bars ? (
            <div aria-hidden="true" className="absolute inset-0">
              {geo.ys.map((ys, k) =>
                ys.map((v, i) => {
                  if (v === null) return null;
                  const rawValue = vals[k]?.[i];
                  const isNeg = v > geo.zero;
                  const topPct = Math.min(v, geo.zero);
                  const heightPct = Math.max(0.8, Math.abs(geo.zero - v));
                  const isOverLimit =
                    limitY !== null &&
                    limit &&
                    isFiniteNumber(rawValue) &&
                    rawValue > limit.value &&
                    !series[k]?.previous;
                  const cutPct =
                    isOverLimit && heightPct > 0
                      ? Math.max(0, Math.min(100, ((geo.zero - limitY) / heightPct) * 100))
                      : 100;
                  const dim = active !== null && active !== i;
                  const bg = isOverLimit
                    ? `linear-gradient(to top, ${colors[k]} ${cutPct}%, ${overColor} ${cutPct}%)`
                    : colors[k];

                  return (
                    <span
                      className={cn(
                        "absolute min-h-[2px] transition-opacity duration-150",
                        isNeg ? "rounded-b-[3px] rounded-t-[1px]" : "rounded-t-[3px] rounded-b-[1px]",
                        series[k]?.previous && (dim ? "opacity-15" : "opacity-35"),
                        !series[k]?.previous && dim && "opacity-35"
                      )}
                      key={`${k}-${i}`}
                      style={{
                        left: `calc(${(i + 0.5) * slot}% + ${k - series.length / 2} * ${barW} + 1px)`,
                        width: `calc(${barW} - 2px)`,
                        top: `${topPct}%`,
                        height: `${heightPct}%`,
                        background: bg,
                      }}
                    />
                  );
                })
              )}
            </div>
          ) : (
            <svg
              aria-hidden="true"
              className="absolute inset-0 size-full overflow-visible"
              preserveAspectRatio="none"
              viewBox="0 0 100 100"
            >
              {variant === "area" || spark ? (
                <defs>
                  {series.map((_, k) => (
                    <linearGradient id={`${uid}-f${k}`} key={k} x1="0" x2="0" y1="0" y2="1">
                      <stop offset="0" stopColor={colors[k]} stopOpacity={spark ? 0.14 : 0.16} />
                      <stop offset="1" stopColor={colors[k]} stopOpacity="0" />
                    </linearGradient>
                  ))}
                </defs>
              ) : null}
              {variant === "area" || spark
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
          )}

          {!bars && !geo.empty
            ? shapes.flatMap((shape, k) =>
                shape.lone.map(([px, py]) => (
                  <span
                    aria-hidden="true"
                    className="pointer-events-none absolute -mt-[3px] -ml-[3px] size-1.5 rounded-full ring-2 ring-card"
                    key={`p-${k}-${px}`}
                    style={{ left: `${px}%`, top: `${py}%`, background: colors[k] }}
                  />
                ))
              )
            : null}

          {!bars && !geo.empty ? (
            <TrendHoverMarker
              active={active !== null}
              colors={colors}
              cur={cur}
              series={series}
              spark={spark}
              xPercent={xOf(cur)}
              ys={geo.ys}
            />
          ) : null}

          {hasEndLabels ? <TrendDirectLabels items={directLabels} /> : null}

          {tooltip && !geo.empty ? (
            <TrendTooltipOverlay
              active={active !== null}
              flip={flip}
              fmt={fmt}
              head={head}
              lead={lead}
              leadY={lead && geo.ys[lead.key]?.[cur] != null ? geo.ys[lead.key]![cur]! : 50}
              limit={limit}
              nudge={nudge}
              rows={rows}
              tagged={tagged}
              tipRef={tipRef}
              xPercent={xOf(cur)}
            />
          ) : null}
        </div>
      </div>

      {showX ? (
        <div
          aria-hidden="true"
          className={cn(
            "relative h-4 min-w-0 text-transcript-caption leading-4 text-subtle",
            showY ? "col-start-2" : "col-start-1",
            hasEndLabels && "mr-16 @[360px]/chart:mr-20"
          )}
        >
          {axisPoints.map(i => {
            const isMid = i !== 0 && i !== count - 1;
            const translateClass =
              !bars && count > 1
                ? i === 0
                  ? "translate-x-0"
                  : i === count - 1
                    ? "-translate-x-full"
                    : "-translate-x-1/2"
                : "-translate-x-1/2";
            return (
              <span
                className={cn(
                  "absolute top-0 max-w-[38%] truncate whitespace-nowrap",
                  translateClass,
                  isMid && "hidden @[320px]/chart:inline"
                )}
                key={i}
                style={{ left: `${xOf(i)}%` }}
              >
                {labels[i]}
              </span>
            );
          })}
        </div>
      ) : null}
    </div>
  );
}
