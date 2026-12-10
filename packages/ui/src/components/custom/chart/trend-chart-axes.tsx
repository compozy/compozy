/**
 * Axes for `TrendChart`: three Y labels (max, middle, min) and three X labels (first, middle,
 * last). The middle X label hides below a 320 px chart width.
 */
import { cn } from "../../../lib/utils";
import type { ChartGeometry } from "./chart-geometry";
import type { TrendChartModel } from "./trend-chart-model";

/** Stretches with the plot row; the negative margin centers the first and last labels on the grid lines. */
export function TrendYAxis({
  geo,
  axisFormat,
}: {
  geo: ChartGeometry;
  axisFormat: (n: number) => string;
}) {
  return (
    <div
      aria-hidden="true"
      className="-my-2 flex min-w-0 flex-col justify-between text-right text-transcript-caption leading-4 text-subtle"
      data-slot="chart-y-axis"
    >
      {geo.empty ? null : (
        <>
          <span className="whitespace-nowrap">{axisFormat(geo.max)}</span>
          <span className="whitespace-nowrap">{axisFormat((geo.max + geo.min) / 2)}</span>
          <span className="whitespace-nowrap">{axisFormat(geo.min)}</span>
        </>
      )}
    </div>
  );
}

export function TrendXAxis({
  labels,
  model,
  offset,
  endLabels,
}: {
  labels: readonly string[];
  model: TrendChartModel;
  offset: boolean;
  endLabels: boolean;
}) {
  const { count, bars, axisPoints, xs } = model;
  return (
    <div
      aria-hidden="true"
      className={cn(
        "relative h-4 min-w-0 text-transcript-caption leading-4 text-subtle",
        offset ? "col-start-2" : "col-start-1",
        endLabels && "mr-16 @[360px]/chart:mr-20"
      )}
      data-slot="chart-x-axis"
    >
      {axisPoints.map(point => {
        const middle = point !== 0 && point !== count - 1;
        const edge = !bars && count > 1;
        return (
          <span
            className={cn(
              "absolute top-0 max-w-[38%] truncate whitespace-nowrap",
              edge && point === 0
                ? "translate-x-0"
                : edge && point === count - 1
                  ? "-translate-x-full"
                  : "-translate-x-1/2",
              middle && "hidden @[320px]/chart:inline"
            )}
            key={`x-${point}`}
            style={{ left: `${xs[point] ?? 50}%` }}
          >
            {labels[point]}
          </span>
        );
      })}
    </div>
  );
}
