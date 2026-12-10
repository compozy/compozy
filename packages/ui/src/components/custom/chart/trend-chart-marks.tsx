/**
 * Data marks for `TrendChart`: grouped bars (with the over-limit tint from AffectUI
 * `token-budget-clean.tsx`) and the plain-SVG line/area paths. Nothing animates on mount.
 */
import { useId } from "react";

import { cn } from "../../../lib/utils";
import { isFiniteNumber } from "./chart-format";
import type { ChartLimit, PlotSeries } from "./chart-types";
import type { TrendChartModel } from "./trend-chart-model";

const OVER_COLOR = "var(--color-warning)";

export function TrendBars({
  model,
  series,
  active,
  limit,
}: {
  model: TrendChartModel;
  series: readonly PlotSeries[];
  active: number | null;
  limit?: ChartLimit;
}) {
  const { geo, slot, barWidth, limitY, values, colors } = model;
  return (
    <div aria-hidden="true" className="absolute inset-0" data-slot="chart-bars">
      {geo.ys.map((ys, k) =>
        ys.map((v, i) => {
          const entry = series[k];
          if (v === null || !entry) return null;
          const raw = values[k]?.[i];
          const negative = v > geo.zero;
          const height = Math.max(0.8, Math.abs(geo.zero - v));
          const overLimit =
            limitY !== null && limit && isFiniteNumber(raw) && raw > limit.value && !entry.previous;
          const cut = overLimit
            ? Math.max(0, Math.min(100, ((geo.zero - limitY) / height) * 100))
            : 100;
          const dim = active !== null && active !== i;
          return (
            <span
              className={cn(
                "absolute min-h-[2px] transition-opacity duration-150",
                negative ? "rounded-t-[1px] rounded-b-[3px]" : "rounded-t-[3px] rounded-b-[1px]",
                entry.previous && (dim ? "opacity-15" : "opacity-35"),
                !entry.previous && dim && "opacity-35"
              )}
              key={`${entry.key}:${model.xs[i] ?? 0}`}
              style={{
                left: `calc(${(i + 0.5) * slot}% + ${k - series.length / 2} * ${barWidth} + 1px)`,
                width: `calc(${barWidth} - 2px)`,
                top: `${Math.min(v, geo.zero)}%`,
                height: `${height}%`,
                background: overLimit
                  ? `linear-gradient(to top, ${colors[k]} ${cut}%, ${OVER_COLOR} ${cut}%)`
                  : colors[k],
              }}
            />
          );
        })
      )}
    </div>
  );
}

export function TrendLines({
  model,
  series,
  variant,
  label,
}: {
  model: TrendChartModel;
  series: readonly PlotSeries[];
  variant: "line" | "area" | "sparkline";
  label: string;
}) {
  const uid = useId().replace(/:/gu, "");
  const filled = variant === "area" || variant === "sparkline";
  const spark = variant === "sparkline";
  const names = series.map(entry => entry.label).join(", ");
  return (
    <svg
      aria-label={`${label}: ${names}`}
      className="absolute inset-0 size-full overflow-visible"
      preserveAspectRatio="none"
      role="img"
      viewBox="0 0 100 100"
    >
      {filled ? (
        <defs>
          {series.map((entry, k) => (
            <linearGradient id={`${uid}-${entry.key}`} key={entry.key} x1="0" x2="0" y1="0" y2="1">
              <stop offset="0" stopColor={model.colors[k]} stopOpacity={spark ? 0.14 : 0.16} />
              <stop offset="1" stopColor={model.colors[k]} stopOpacity="0" />
            </linearGradient>
          ))}
        </defs>
      ) : null}
      {filled
        ? series.map((entry, k) =>
            entry.previous ? null : (
              <path
                d={model.shapes[k]?.area ?? ""}
                fill={`url(#${uid}-${entry.key})`}
                key={`area-${entry.key}`}
                stroke="none"
              />
            )
          )
        : null}
      {series.map((entry, k) => (
        <path
          d={model.shapes[k]?.line ?? ""}
          data-previous={entry.previous ? "true" : undefined}
          fill="none"
          key={`line-${entry.key}`}
          stroke={model.colors[k]}
          strokeDasharray={entry.previous ? "3 3" : undefined}
          strokeLinecap="round"
          strokeLinejoin="round"
          strokeWidth={entry.previous ? 1.25 : 1.5}
          vectorEffect="non-scaling-stroke"
        />
      ))}
    </svg>
  );
}

export function TrendLonePoints({
  model,
  series,
}: {
  model: TrendChartModel;
  series: readonly PlotSeries[];
}) {
  return (
    <>
      {model.shapes.map((shape, k) =>
        shape.lone.map(([px, py]) => (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute -mt-[3px] -ml-[3px] size-1.5 rounded-full ring-2 ring-card"
            key={`${series[k]?.key ?? k}:${px}`}
            style={{ left: `${px}%`, top: `${py}%`, background: model.colors[k] }}
          />
        ))
      )}
    </>
  );
}
