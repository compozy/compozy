import { cn } from "../lib/utils";
import { chartScale, chartY, type ChartSeries } from "../lib/chart-scale";

export interface ChartProps {
  kind: "bar" | "line";
  series: ChartSeries[];
  /** Optional x-axis labels; when present they must match the series length. */
  categories?: string[];
  /** Accessible description of what the values measure. */
  valueLabel?: string;
  className?: string;
  "data-testid"?: string;
}

const SERIES_INK = [
  "var(--color-brand)",
  "var(--color-info)",
  "var(--color-success)",
  "var(--color-warning)",
];

const VIEW_WIDTH = 100;
const VIEW_HEIGHT = 44;
const PLOT_BOTTOM = 34;

/**
 * A generic bar or line chart drawn as inline SVG: no canvas, no chart
 * dependency, no remote asset. The series shape is validated by the owner
 * before render, so geometry only has to stay proportional and legible.
 */
export function Chart({
  kind,
  series,
  categories,
  valueLabel,
  className,
  "data-testid": testId,
}: ChartProps) {
  const scale = chartScale(series);
  const count = Math.max(1, ...series.map(item => item.values.length));
  const slot = VIEW_WIDTH / count;
  const barWidth = series.length > 0 ? (slot * 0.7) / series.length : slot * 0.7;
  const summary = chartSummary(kind, series, valueLabel);

  return (
    <figure
      className={cn("m-0 flex flex-col gap-2", className)}
      data-slot="chart"
      data-testid={testId}
    >
      <svg
        aria-label={summary}
        className="h-40 w-full overflow-visible"
        preserveAspectRatio="none"
        role={valueLabel ? "img" : "group"}
        viewBox={`0 0 ${VIEW_WIDTH} ${VIEW_HEIGHT}`}
      >
        <line
          className="stroke-line-soft"
          strokeWidth="0.2"
          x1="0"
          x2={VIEW_WIDTH}
          y1={PLOT_BOTTOM}
          y2={PLOT_BOTTOM}
        />
        {series.map((item, seriesIndex) => (
          <g key={item.name} style={{ color: SERIES_INK[seriesIndex % SERIES_INK.length] }}>
            {kind === "bar" ? (
              item.values.map((value, valueIndex) => {
                const y = chartY(value, scale);
                return (
                  <rect
                    fill="currentColor"
                    key={`${item.name}-${valueIndex}`}
                    opacity={0.85}
                    rx="0.6"
                    width={Math.max(0.6, barWidth)}
                    x={
                      valueIndex * slot +
                      seriesIndex * barWidth +
                      (slot - barWidth * series.length) / 2
                    }
                    y={y}
                    height={Math.max(0, PLOT_BOTTOM - y)}
                  />
                );
              })
            ) : (
              <polyline
                fill="none"
                points={item.values
                  .map((value, valueIndex) => {
                    const x = valueIndex * slot + slot / 2;
                    return `${x},${chartY(value, scale)}`;
                  })
                  .join(" ")}
                stroke="currentColor"
                strokeLinecap="round"
                strokeWidth="0.8"
              />
            )}
          </g>
        ))}
      </svg>
      {categories && categories.length > 0 ? (
        <div className="flex w-full justify-between text-caption text-muted-foreground">
          {categories.map(category => (
            <span key={category}>{category}</span>
          ))}
        </div>
      ) : null}
      <figcaption className="flex flex-wrap gap-3 text-caption text-muted-foreground">
        {series.map((item, index) => (
          <span className="flex items-center gap-1.5" key={item.name}>
            <span
              aria-hidden
              className="size-2 rounded-full"
              style={{ background: SERIES_INK[index % SERIES_INK.length] }}
            />
            {item.name}
          </span>
        ))}
      </figcaption>
    </figure>
  );
}

function chartSummary(kind: string, series: ChartSeries[], valueLabel?: string): string {
  const label = valueLabel?.trim() ? `${valueLabel.trim()}: ` : `${kind} chart: `;
  return `${label}${series.map(item => `${item.name} (${item.values.join(", ")})`).join("; ")}`;
}
