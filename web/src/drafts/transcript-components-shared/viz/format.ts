/**
 * Shared numeric, scale, and share formatters ported from AffectUI `-clean` sources
 * (`trend-chart-clean.tsx`, `compact-breakdown-clean.tsx`, `data-table-clean.tsx`).
 *
 * Keeps real Unicode minus signs (`−`), clean halving ticks (`30 → 15 → 0`), `<1%`/`>99%`
 * guard rails, and defensive finite-number guards so broken numbers never render as `NaN`.
 */
import type { GoodWhen, NumericFormat, TranscriptTone } from "../types";

export const isFiniteNumber = (n: unknown): n is number =>
  typeof n === "number" && Number.isFinite(n);

/** Hoisted `Intl` formatters: at most N fraction digits, indexed by N (0–2). */
const MAX_FRACTION_FORMATS: readonly Intl.NumberFormat[] = [
  new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 }),
  new Intl.NumberFormat("en-US", { maximumFractionDigits: 1 }),
  new Intl.NumberFormat("en-US", { maximumFractionDigits: 2 }),
];

const maxFractionFormat = (digits: number): Intl.NumberFormat =>
  MAX_FRACTION_FORMATS[digits] ?? MAX_FRACTION_FORMATS[1]!;

const CURRENCY_WHOLE = new Intl.NumberFormat("en-US", {
  minimumFractionDigits: 0,
  maximumFractionDigits: 0,
});

const CURRENCY_CENTS = new Intl.NumberFormat("en-US", {
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});

const SHORT_DATE = new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric" });

/** Replaces ASCII hyphen-minus at the start of formatted numbers with Unicode minus (`−`). */
export const withRealMinus = (text: string): string => text.replace(/^-/u, "\u2212");

/** `0.0004 → "0.0004"`, `4200 → "4.2k"`, `12,345,678 → "12M"`. Ported from `trend-chart-clean.tsx`. */
export function compactNumber(n: number): string {
  if (!isFiniteNumber(n)) return "—";
  const abs = Math.abs(n);
  if (abs >= 1e12) return withRealMinus(`${+(n / 1e12).toFixed(abs >= 1e13 ? 0 : 1)}T`);
  if (abs >= 1e9) return withRealMinus(`${+(n / 1e9).toFixed(abs >= 1e10 ? 0 : 1)}B`);
  if (abs >= 1e6) return withRealMinus(`${+(n / 1e6).toFixed(abs >= 1e7 ? 0 : 1)}M`);
  if (abs >= 1000) return withRealMinus(`${+(n / 1000).toFixed(abs >= 10000 ? 0 : 1)}k`);
  if (abs > 0 && abs < 1) return withRealMinus(`${+n.toPrecision(2)}`);
  return withRealMinus(`${Math.round(n)}`);
}

/** Formatter wrapper that never throws or yields blank text. Ported from `trend-chart-clean.tsx`. */
export function safeFormat(format: (n: number) => string, n: number): string {
  if (!isFiniteNumber(n)) return "—";
  try {
    const formatted = format(n);
    return formatted == null || formatted === "" ? compactNumber(n) : String(formatted);
  } catch {
    return compactNumber(n);
  }
}

/** Rounds the top of the axis up to a value that halves cleanly: `30 → 15 → 0`, `$8k → $4k → $0`. */
export function niceMax(max: number): number {
  if (!isFiniteNumber(max) || max <= 0) return 1;
  const half = max / 2;
  const pow = 10 ** Math.floor(Math.log10(half));
  const step = [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10].find(s => s * pow >= half) ?? 10;
  return step * pow * 2;
}

/** Zoomed axis range for rates and averages (`zero={false}`), never dipping below zero for positive data. */
export function niceRange(lo: number, hi: number): [number, number] {
  const span = hi - lo || Math.abs(hi) || 1;
  let a = lo - span * 0.2;
  const b = hi + span * 0.2;
  if (lo >= 0 && a < 0) a = 0;
  const raw = (b - a) / 2;
  const pow = 10 ** Math.floor(Math.log10(raw));
  for (const factor of [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10, 15, 20]) {
    const step = factor * pow;
    const from = Math.floor(a / step) * step;
    if (from + 2 * step >= b) return [from, from + 2 * step];
  }
  return [a, b];
}

/** Share guard from `compact-breakdown-clean.tsx`: tiny shares say `<1%`, near-whole shares say `>99%`. */
export function formatSharePercent(value: number): string {
  if (!isFiniteNumber(value) || value <= 0) return "0%";
  if (value > 0 && value < 1) return "<1%";
  if (value > 99 && value < 100) return ">99%";
  return `${Math.round(value)}%`;
}

const WHOLE_NUMBER = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 });
const SHORT_NUMBER = new Intl.NumberFormat("en-US", { maximumFractionDigits: 2 });

function formatCurrency(n: number, code: "USD" | "EUR", compactAxis: boolean): string {
  const abs = Math.abs(n);
  const symbol = code === "EUR" ? "€" : "$";
  const sign = n < 0 ? "\u2212" : "";
  if (compactAxis || abs >= 1e6) {
    if (abs >= 1e9) return `${sign}${symbol}${+(abs / 1e9).toFixed(abs >= 1e10 ? 0 : 1)}B`;
    if (abs >= 1e6) return `${sign}${symbol}${+(abs / 1e6).toFixed(abs >= 1e7 ? 0 : 1)}M`;
    if (abs >= 1000) return `${sign}${symbol}${+(abs / 1000).toFixed(abs >= 10000 ? 0 : 1)}k`;
  }
  const hasCents = !Number.isInteger(abs) && abs < 1000;
  const formatted = (hasCents ? CURRENCY_CENTS : CURRENCY_WHOLE).format(abs);
  return `${sign}${symbol}${formatted}`;
}

/** Formats seconds into concise human duration (`42s`, `5h`, `6m 42s`, `1d 4h`). */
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

/** Formats a raw number using the declared `NumericFormat` and optional unit suffix. */
export function formatMetricValue(
  value: number,
  format: NumericFormat = "number",
  options?: { compactAxis?: boolean; unit?: string }
): string {
  if (!isFiniteNumber(value)) return "—";
  const compactAxis = Boolean(options?.compactAxis);
  let out: string;

  switch (format) {
    case "compact":
      out = compactNumber(value);
      break;
    case "currency":
    case "currency:USD":
      out = formatCurrency(value, "USD", compactAxis);
      break;
    case "currency:EUR":
      out = formatCurrency(value, "EUR", compactAxis);
      break;
    case "percent": {
      const abs = Math.abs(value);
      const digits = compactAxis
        ? Number.isInteger(value)
          ? 0
          : 1
        : abs >= 100
          ? 0
          : abs > 0 && abs < 1
            ? 2
            : 1;
      out = `${withRealMinus(maxFractionFormat(digits).format(value))}%`;
      break;
    }
    case "duration":
      out = formatDurationSeconds(value);
      break;
    case "temp:C":
      out = `${withRealMinus(String(Math.round(value)))}${compactAxis ? "°" : "\u00a0°C"}`;
      break;
    case "temp:F":
      out = `${withRealMinus(String(Math.round(value)))}${compactAxis ? "°" : "\u00a0°F"}`;
      break;
    case "date":
      out = SHORT_DATE.format(new Date(value));
      break;
    default:
      out = compactAxis
        ? compactNumber(value)
        : withRealMinus((Math.abs(value) >= 1000 ? WHOLE_NUMBER : SHORT_NUMBER).format(value));
      break;
  }

  return options?.unit ? `${out}\u00a0${options.unit}` : out;
}

export interface ComputedDelta {
  direction: "up" | "down" | "flat";
  text: string;
  good: boolean | null;
}

/** Computes a signed change from `value` vs `previous` (`pts` for percent metrics, `%` otherwise). */
export function computeDeltaFromPrevious(
  value: number,
  previous: number,
  format: NumericFormat = "number",
  goodWhen: GoodWhen = "up"
): ComputedDelta | null {
  if (!isFiniteNumber(value) || !isFiniteNumber(previous)) return null;
  const isRate = format === "percent";
  if (!isRate && previous === 0) return null;

  const rawChange = isRate ? value - previous : ((value - previous) / Math.abs(previous)) * 100;
  if (!Number.isFinite(rawChange)) return null;

  const abs = Math.abs(rawChange);
  if (abs < 0.05) {
    return { direction: "flat", text: isRate ? "0 pts" : "0%", good: null };
  }
  const direction: "up" | "down" = rawChange > 0 ? "up" : "down";
  const good = (direction === "up") === (goodWhen === "up");
  const digits = abs >= 100 ? 0 : abs < 1 ? 2 : 1;
  const formattedAbs = maxFractionFormat(digits).format(abs);
  return {
    direction,
    text: isRate ? `${formattedAbs}\u00a0pts` : `${formattedAbs}%`,
    good,
  };
}

/**
 * Neutral CompozyOS viz ink ramp for stacked bars and breakdown segments (`tokens.css` §viz).
 * Never uses rainbow hues; signal tones only appear when a series explicitly carries that state.
 */
export const VIZ_INK_RAMP = [
  "var(--color-fg)",
  "color-mix(in srgb, var(--color-fg) 52%, transparent)",
  "color-mix(in srgb, var(--color-fg) 28%, transparent)",
  "color-mix(in srgb, var(--color-fg) 16%, transparent)",
  "color-mix(in srgb, var(--color-fg) 9%, transparent)",
] as const;

export function toneColorVar(tone?: TranscriptTone): string | null {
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

export function prefersReducedMotion(): boolean {
  if (typeof window === "undefined") return true;
  if (document.documentElement.dataset.reduceMotion === "true") return true;
  return window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false;
}
