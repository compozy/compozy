/**
 * Pure parsing, formatting, clamping, and step-grid math ported from AffectUI
 * `number-input-clean.tsx`. Kept free of React so components stay clean and fast.
 */

export interface NumberSeparators {
  group: string;
  decimal: string;
  decimals: boolean;
}

const DEFAULT_FORMATTER = new Intl.NumberFormat("en-US");
const ALLOWED_INPUT_CHARS = /[^\d.,'’\s\u00a0\u202f\-−]/g;

export function sanitizeNumberDraft(raw: string): string {
  return raw.replace(ALLOWED_INPUT_CHARS, "");
}

export function formatStepNumber(value: number, formatOptions?: Intl.NumberFormatOptions): string {
  if (!formatOptions) return DEFAULT_FORMATTER.format(value);
  return new Intl.NumberFormat("en-US", formatOptions).format(value);
}

export function readSeparators(formatOptions?: Intl.NumberFormatOptions): NumberSeparators {
  const formatter = formatOptions
    ? new Intl.NumberFormat("en-US", formatOptions)
    : DEFAULT_FORMATTER;
  const parts = formatter.formatToParts(-12345.6789);
  const group = parts.find(part => part.type === "group")?.value ?? ",";
  const decimal = parts.find(part => part.type === "decimal")?.value ?? ".";
  const decimals = (formatter.resolvedOptions().minimumFractionDigits ?? 0) > 0;
  return { group, decimal, decimals };
}

export function roundToStep(value: number, step: number): number {
  const places = Math.max(10, (String(step).split(".")[1] ?? "").length);
  return Number(value.toFixed(Math.min(places, 15)));
}

/**
 * Parses typed user text into a number, `null` when empty, or `NaN` when unreadable.
 * Preserves negative inputs so range validation can display a truthful error.
 */
export function parseNumberDraft(text: string, marks: NumberSeparators): number | null {
  let cleaned = text.replace(/[\s\u00a0\u202f]/g, "");
  if (cleaned === "") return null;
  if (marks.group) cleaned = cleaned.split(marks.group).join("");
  if (marks.decimal !== ".") cleaned = cleaned.split(marks.decimal).join(".");
  const negative = /^[-−]|[-−]$|^\(.*\)$/.test(cleaned);
  cleaned = cleaned.replace(/[^\d.]/g, "");
  if (cleaned === "" || cleaned === "." || (cleaned.match(/\./g)?.length ?? 0) > 1)
    return Number.NaN;
  const parsed = Number(cleaned) * (negative ? -1 : 1);
  return parsed;
}

/**
 * Computes the next snapped value on the step grid when stepping up or down.
 * Respects `min` and `max` bounds and lands cleanly on the grid when off-grid.
 */
export function computeNudgedValue({
  current,
  dir,
  by,
  step,
  min,
  max,
}: {
  current: number | null;
  dir: 1 | -1;
  by: number;
  step: number;
  min?: number;
  max?: number;
}): number {
  const lo = min ?? Number.NEGATIVE_INFINITY;
  const hi = max ?? Number.POSITIVE_INFINITY;
  const clamp = (v: number) => Math.min(hi, Math.max(lo, v));
  const origin = Number.isFinite(lo) ? lo : 0;

  if (current === null || !Number.isFinite(current)) {
    return clamp(origin);
  }
  if (by !== step) {
    const snapped = origin + Math.round((current + dir * by - origin) / step) * step;
    return clamp(roundToStep(snapped, step));
  }
  const index = (current - origin) / by;
  const snappedIndex = dir > 0 ? Math.floor(index + 1e-9) + 1 : Math.ceil(index - 1e-9) - 1;
  return clamp(roundToStep(origin + snappedIndex * by, by));
}
