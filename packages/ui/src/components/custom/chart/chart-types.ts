export type ChartKind = "line" | "area" | "bar" | "stacked" | "sparkline" | "heatmap";

/** Signal tone a series may carry. Magnitude stays in neutral viz ink. */
export type ChartTone = "neutral" | "info" | "success" | "warning" | "danger";

/** `number | compact | currency:<ISO 4217> | percent | duration | date`. */
export type ChartNumberFormat = string;

/** A named number format, or a caller formatter for values outside the named set. */
export type ChartFormat = ChartNumberFormat | ((value: number) => string);

export interface ChartSeries {
  label: string;
  /** One value per label. `null` is a gap. */
  values: readonly (number | null)[];
  /** Previous-period values, drawn dashed behind the series. */
  previous?: readonly (number | null)[];
  tone?: ChartTone;
  /** Token color (`var(--color-…)`) when the caller owns the color meaning. */
  color?: string;
}

export interface ChartLimit {
  value: number;
  label: string;
}

/** One drawn row after `previous` values become their own dashed row. */
export interface PlotSeries {
  key: string;
  label: string;
  values: readonly (number | null)[];
  previous: boolean;
  tone?: ChartTone;
  color?: string;
}
