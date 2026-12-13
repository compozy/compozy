/**
 * Number formatting for charts and data blocks, ported from the AffectUI `-clean` sources:
 * real minus signs, compact tiers, clean halving axis tops, `<1%`/`>99%` share guards, and
 * guards that print "—" instead of `NaN`.
 */
import type { ChartFormat, ChartTone } from "./chart-types";

const MINUS = "−";
const NBSP = " ";

const WHOLE_NUMBER = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 });
const SHORT_NUMBER = new Intl.NumberFormat("en-US", { maximumFractionDigits: 2 });
const PERCENT_0 = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 });
const PERCENT_1 = new Intl.NumberFormat("en-US", { maximumFractionDigits: 1 });
const PERCENT_2 = new Intl.NumberFormat("en-US", { maximumFractionDigits: 2 });
const SHORT_DATE = new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric" });

export function isFiniteNumber(value: unknown): value is number {
  return typeof value === "number" && Number.isFinite(value);
}

/** Replaces the ASCII hyphen-minus at the start of a number with a real minus sign. */
export function withRealMinus(text: string): string {
  return text.replace(/^-/u, MINUS);
}

function tier(abs: number, n: number, size: number, suffix: string): string {
  return withRealMinus(`${+(n / size).toFixed(abs >= size * 10 ? 0 : 1)}${suffix}`);
}

/** `4200 → 4.2k`, `12,345,678 → 12M`, `0.0004 → 0.0004`. */
export function compactNumber(n: number): string {
  if (!isFiniteNumber(n)) return "—";
  const abs = Math.abs(n);
  if (abs >= 1e12) return tier(abs, n, 1e12, "T");
  if (abs >= 1e9) return tier(abs, n, 1e9, "B");
  if (abs >= 1e6) return tier(abs, n, 1e6, "M");
  if (abs >= 1000) return tier(abs, n, 1000, "k");
  if (abs > 0 && abs < 1) return withRealMinus(`${+n.toPrecision(2)}`);
  return withRealMinus(`${Math.round(n)}`);
}

/** Runs a formatter that may throw or return blank text, and falls back to compact digits. */
export function safeFormat(format: (n: number) => string, n: number): string {
  if (!isFiniteNumber(n)) return "—";
  try {
    const formatted = format(n);
    return formatted === "" ? compactNumber(n) : String(formatted);
  } catch {
    return compactNumber(n);
  }
}

/** Rounds the axis top up to a value that halves cleanly: `30 → 15 → 0`. */
export function niceMax(max: number): number {
  if (!isFiniteNumber(max) || max <= 0) return 1;
  const half = max / 2;
  const pow = 10 ** Math.floor(Math.log10(half));
  const step = [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10].find(s => s * pow >= half) ?? 10;
  return step * pow * 2;
}

/** Zoomed axis range for rates and averages, never below zero for positive data. */
export function niceRange(lo: number, hi: number): [number, number] {
  const span = hi - lo || Math.abs(hi) || 1;
  let from = lo - span * 0.2;
  const to = hi + span * 0.2;
  if (lo >= 0 && from < 0) from = 0;
  const raw = (to - from) / 2;
  const pow = 10 ** Math.floor(Math.log10(raw));
  for (const factor of [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10, 15, 20]) {
    const step = factor * pow;
    const start = Math.floor(from / step) * step;
    if (start + 2 * step >= to) return [start, start + 2 * step];
  }
  return [from, to];
}

/** Tiny shares read `<1%`, near-whole shares read `>99%`. */
export function formatSharePercent(value: number): string {
  if (!isFiniteNumber(value) || value <= 0) return "0%";
  if (value < 1) return "<1%";
  if (value > 99 && value < 100) return ">99%";
  return `${Math.round(value)}%`;
}

/** Seconds as a short duration: `42s`, `6m 42s`, `5h`, `1d 4h`. */
export function formatDurationSeconds(seconds: number): string {
  if (!isFiniteNumber(seconds) || seconds < 0) return "—";
  const rounded = Math.round(seconds);
  if (rounded < 60) return `${rounded}s`;
  const minutes = Math.floor(rounded / 60);
  const remSec = rounded % 60;
  if (minutes < 60) return remSec > 0 ? `${minutes}m ${remSec}s` : `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  const remMin = minutes % 60;
  if (hours < 24) return remMin > 0 ? `${hours}h ${remMin}m` : `${hours}h`;
  const days = Math.floor(hours / 24);
  const remHours = hours % 24;
  return remHours > 0 ? `${days}d ${remHours}h` : `${days}d`;
}

function currencyCode(format: string): string | null {
  const match = /^currency:([A-Z]{3})$/u.exec(format);
  return match ? (match[1] ?? null) : null;
}

function currencySymbol(code: string): string {
  try {
    return (0)
      .toLocaleString("en-US", { style: "currency", currency: code, maximumFractionDigits: 0 })
      .replace(/[\d\s.,]/gu, "");
  } catch {
    return `${code}${NBSP}`;
  }
}

function formatCurrency(value: number, code: string, compactAxis: boolean): string {
  const abs = Math.abs(value);
  const sign = value < 0 ? MINUS : "";
  const symbol = currencySymbol(code);
  if ((compactAxis && abs >= 1000) || abs >= 1e6) {
    return `${sign}${symbol}${compactNumber(abs)}`;
  }
  const digits = !Number.isInteger(abs) && abs < 1000 ? 2 : 0;
  const digitsText = abs.toLocaleString("en-US", {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  });
  return `${sign}${symbol}${digitsText}`;
}

function formatPercent(value: number, compactAxis: boolean): string {
  const abs = Math.abs(value);
  if (compactAxis) {
    return `${withRealMinus((Number.isInteger(value) ? PERCENT_0 : PERCENT_1).format(value))}%`;
  }
  const formatter = abs >= 100 ? PERCENT_0 : abs > 0 && abs < 1 ? PERCENT_2 : PERCENT_1;
  return `${withRealMinus(formatter.format(value))}%`;
}

/**
 * Formats a raw number with a named format. `percent` values are in percent units
 * (`3.4 → 3.4%`), `duration` values are seconds, and `date` values are epoch milliseconds.
 */
export function formatNumber(value: number, format = "number", compactAxis = false): string {
  if (!isFiniteNumber(value)) return "—";
  const code = currencyCode(format);
  if (code) return formatCurrency(value, code, compactAxis);
  switch (format) {
    case "compact":
      return compactNumber(value);
    case "percent":
      return formatPercent(value, compactAxis);
    case "duration":
      return formatDurationSeconds(value);
    case "date": {
      const date = new Date(value);
      return isFiniteNumber(date.getTime()) ? SHORT_DATE.format(date) : "—";
    }
    default:
      if (compactAxis) return compactNumber(value);
      return withRealMinus((Math.abs(value) >= 1000 ? WHOLE_NUMBER : SHORT_NUMBER).format(value));
  }
}

/** Resolves a named format or a caller formatter into one guarded formatter. */
export function resolveChartFormatter(
  format: ChartFormat | undefined,
  compactAxis = false
): (value: number) => string {
  if (typeof format === "function") return value => safeFormat(format, value);
  return value => safeFormat(n => formatNumber(n, format ?? "number", compactAxis), value);
}

export interface SignedDelta {
  direction: "up" | "down" | "flat";
  /** Signed text with a real minus sign, e.g. `+$1.2k`, `−6`, `+0.5 pts`. */
  text: string;
  /** `true` when the move matches `goodWhen`; `null` when flat. */
  good: boolean | null;
}

/** The change from `previous` to `value`, formatted in the value's own format. */
export function signedDelta(
  value: number,
  previous: number,
  format = "number",
  goodWhen: "up" | "down" = "up"
): SignedDelta | null {
  if (!isFiniteNumber(value) || !isFiniteNumber(previous)) return null;
  const diff = value - previous;
  if (Math.abs(diff) < 1e-9) return { direction: "flat", text: "0", good: null };
  const direction = diff > 0 ? "up" : "down";
  const sign = diff > 0 ? "+" : MINUS;
  const magnitude =
    format === "percent"
      ? `${PERCENT_1.format(Math.abs(diff))}${NBSP}pts`
      : formatNumber(Math.abs(diff), format);
  return {
    direction,
    text: `${sign}${magnitude}`,
    good: (direction === "up") === (goodWhen === "up"),
  };
}

/** Neutral viz ink ramp for parts of a whole. Signal hues appear only through `tone`. */
export const VIZ_INK_RAMP = [
  "var(--color-fg)",
  "color-mix(in srgb, var(--color-fg) 52%, transparent)",
  "color-mix(in srgb, var(--color-fg) 28%, transparent)",
  "color-mix(in srgb, var(--color-fg) 16%, transparent)",
  "color-mix(in srgb, var(--color-fg) 9%, transparent)",
] as const;

export function inkAt(index: number): string {
  return VIZ_INK_RAMP[index % VIZ_INK_RAMP.length] ?? VIZ_INK_RAMP[0];
}

export function toneColorVar(tone?: ChartTone): string | null {
  switch (tone) {
    case "success":
      return "var(--color-success)";
    case "warning":
      return "var(--color-warning)";
    case "danger":
      return "var(--color-destructive)";
    case "info":
      return "var(--color-info)";
    default:
      return null;
  }
}
