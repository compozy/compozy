import { cn } from "../../lib/utils";
import {
  LANE_AXIS_BREAK_PX,
  laneAxisCssAt,
  placeOnLaneAxis,
  type PlacedLaneFold,
} from "./lane-chart-axis";

/** One line of text for each fold, above its band. A line never leaves the track. */
export function LaneChartFoldLabels({
  folds,
  fromMs,
  toMs,
}: {
  folds: readonly PlacedLaneFold[];
  fromMs: number;
  toMs: number;
}) {
  return (
    <ul
      className="m-0 flex list-none flex-col p-0 ps-[calc(var(--lane-label)+0.625rem)]"
      data-slot="lane-chart-fold-labels"
    >
      {folds.map(({ fold, start }) => {
        const point = placeOnLaneAxis(start, fromMs, toMs, folds);
        // The line shifts left by its own position, so it starts at 0% and ends at 100%.
        const share = Math.round(point.frac * 100);
        return (
          <li className="relative h-4" key={fold.id}>
            <span
              className="absolute top-0 max-w-full truncate text-micro whitespace-nowrap text-fg-2 tabular-nums"
              style={{
                left: laneAxisCssAt(point, folds.length),
                transform: `translateX(-${share}%)`,
              }}
            >
              {fold.label}
            </span>
          </li>
        );
      })}
    </ul>
  );
}

/** The bands of the caller's folds in one track. Decoration: the labels carry the words. */
export function LaneChartFoldBands({
  folds,
  fromMs,
  toMs,
}: {
  folds: readonly PlacedLaneFold[];
  fromMs: number;
  toMs: number;
}) {
  return (
    <>
      {folds.map(({ fold, start }) => (
        <span
          aria-hidden="true"
          className={cn(
            "pointer-events-none absolute inset-y-0 border-x border-line-strong",
            fold.uncertain
              ? "border-dotted"
              : "border-dashed bg-[repeating-linear-gradient(135deg,var(--color-surface-2)_0_3px,transparent_3px_9px)]"
          )}
          data-slot="lane-chart-fold"
          data-uncertain={fold.uncertain ? "true" : undefined}
          key={fold.id}
          style={{
            left: laneAxisCssAt(placeOnLaneAxis(start, fromMs, toMs, folds), folds.length),
            width: LANE_AXIS_BREAK_PX,
          }}
        />
      ))}
    </>
  );
}
