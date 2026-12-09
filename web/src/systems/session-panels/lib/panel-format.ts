import type { LaneChartSpanTone } from "@compozy/ui";

/**
 * Block tones are free strings on the wire. The host reads three signals and draws every other
 * tone as neutral, so a program never picks a color outside the token set.
 */
export type PanelSignalTone = "neutral" | "attention" | "danger";

export function panelSignalTone(tone: string | undefined): PanelSignalTone {
  switch (tone) {
    case "attention":
    case "attn":
    case "warning":
      return "attention";
    case "danger":
    case "destructive":
    case "error":
    case "failed":
      return "danger";
    default:
      return "neutral";
  }
}

export function panelToneTextClass(tone: string | undefined): string {
  const signal = panelSignalTone(tone);
  if (signal === "attention") return "text-attn";
  if (signal === "danger") return "text-destructive";
  return "text-fg-strong";
}

/** Metric values are any JSON value; numbers get grouping, other values read as text. */
export function panelMetricValue(value: unknown): string {
  if (typeof value === "number") return Number.isFinite(value) ? value.toLocaleString() : "";
  if (typeof value === "string") return value;
  if (typeof value === "boolean") return value ? "Yes" : "No";
  if (value === null || value === undefined) return "";
  return JSON.stringify(value);
}

/** Same-origin paths only (the daemon refuses any other link, ADR-006). */
export function isSameOriginPath(url: string | undefined): url is string {
  return (
    typeof url === "string" && url.startsWith("/") && !url.startsWith("//") && !url.includes("\\")
  );
}

/** A `ref` reads as a number when it is one (`#12`), else as given. */
export function panelRefLabel(ref: string): string {
  return /^\d+$/.test(ref) ? `#${ref}` : ref;
}

/** A graph weight as a short count: integers plain, fractions to one decimal. */
export function formatGraphWeight(weight: number): string {
  return Number.isInteger(weight) ? String(weight) : weight.toFixed(1);
}

/** Wire tones are free strings; the chart draws five. Anything unknown reads as finished work. */
export function laneSpanTone(tone: string | undefined): LaneChartSpanTone {
  switch (tone) {
    case "running":
    case "working":
    case "active":
      return "running";
    case "waiting":
    case "delegated":
    case "queued":
    case "blocked":
      return "waiting";
    default: {
      const signal = panelSignalTone(tone);
      if (signal === "attention") return "attention";
      if (signal === "danger") return "failed";
      return "done";
    }
  }
}
