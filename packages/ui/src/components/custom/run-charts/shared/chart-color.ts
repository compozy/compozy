/** Colors of the run charts. A name maps to one token, so both themes follow the app. */
export type RunChartColor =
  | "brand"
  | "success"
  | "attention"
  | "danger"
  | "neutral"
  | "quiet"
  | "group-1"
  | "group-2"
  | "group-3"
  | "group-4"
  | "group-5"
  | "group-6"
  | "group-7"
  | "group-8";

const COLOR_VALUE: Record<RunChartColor, string> = {
  brand: "var(--color-brand)",
  success: "var(--color-success)",
  attention: "var(--color-attn)",
  danger: "var(--color-destructive)",
  neutral: "var(--color-indicator)",
  quiet: "var(--color-group-quiet)",
  "group-1": "var(--color-group-1)",
  "group-2": "var(--color-group-2)",
  "group-3": "var(--color-group-3)",
  "group-4": "var(--color-group-4)",
  "group-5": "var(--color-group-5)",
  "group-6": "var(--color-group-6)",
  "group-7": "var(--color-group-7)",
  "group-8": "var(--color-group-8)",
};

const GROUP_COLORS = [
  "group-1",
  "group-2",
  "group-3",
  "group-4",
  "group-5",
  "group-6",
  "group-7",
  "group-8",
] as const satisfies readonly RunChartColor[];

/** The CSS value of a chart color, for an inline style or an SVG attribute. */
export function runChartColor(color: RunChartColor): string {
  return COLOR_VALUE[color];
}

/** The identity color of group `index`. The palette repeats after eight groups. */
export function runChartGroupColor(index: number): RunChartColor {
  const safe = Number.isFinite(index) ? Math.max(0, Math.floor(index)) : 0;
  return GROUP_COLORS[safe % GROUP_COLORS.length] ?? "group-1";
}
