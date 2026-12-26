import * as m from "@compozy/i18n/messages/ui";
import { getLocale, type Locale } from "@compozy/i18n";
import { localeFormatter } from "./locale-formatter";
/**
 * Time formatters consumed by the `<Time>` primitive. Lives inside `@compozy/ui`
 * because the primitive must respect the package boundary (no `web/` imports).
 *
 * `web/src/lib/format-time.ts` re-exports these so application code can consume
 * them without reaching into the UI package internals.
 */

const RELATIVE_THRESHOLDS = [
  { limit: 60_000, divisor: 1_000, unit: "s" }, // < 1 min → seconds
  { limit: 3_600_000, divisor: 60_000, unit: "m" }, // < 1 hour → minutes
  { limit: 86_400_000, divisor: 3_600_000, unit: "h" }, // < 1 day → hours
  { limit: 604_800_000, divisor: 86_400_000, unit: "d" }, // < 1 week → days
] as const;

const absoluteFormatter = localeFormatter(Intl.DateTimeFormat, {
  year: "numeric",
  month: "short",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});

const FALLBACK = "—";

function parseIso(iso: string): number | null {
  const parsed = Date.parse(iso);
  return Number.isFinite(parsed) ? parsed : null;
}

/**
 * Renders a humanised relative time string. Returns `"just now"` when the delta
 * is within 30 seconds. Past timestamps render as `"5m ago"`; future timestamps
 * render as `"in 5m"`. Invalid ISO strings render the `—` sentinel so callers
 * never see a thrown exception in render.
 *
 * `now` has no default: a clock that the React Compiler cannot see freezes the text on screen.
 * A component passes `useRelativeTick`.
 */
export function formatRelativeTime(iso: string, now: number, locale = getLocale()): string {
  const target = parseIso(iso);
  if (target === null) return FALLBACK;

  const deltaMs = now - target;
  const absMs = Math.abs(deltaMs);
  const future = deltaMs < 0;

  if (absMs < 30_000) return m.ui_just_now({}, { locale });

  for (const { limit, divisor, unit } of RELATIVE_THRESHOLDS) {
    if (absMs < limit) {
      const value = Math.max(1, Math.floor(absMs / divisor));
      const suffix = unit === "m" ? m.ui_unit_minute({}, { locale }) : unit;
      return future
        ? m.ui_relative_future({ value, suffix }, { locale })
        : m.ui_relative_past({ value, suffix }, { locale });
    }
  }

  const weeks = Math.floor(absMs / 604_800_000);
  if (weeks < 5)
    return future
      ? m.ui_future_weeks({ weeks }, { locale })
      : m.ui_past_weeks({ weeks }, { locale });
  return formatAbsoluteTime(iso, locale);
}

function shortUnit(unit: string, value: number, locale: Locale) {
  if (unit === "m") return m.ui_unit_minute({}, { locale });
  if (unit === "w") return m.ui_unit_week({}, { locale });
  if (unit === "mo")
    return value === 1 ? m.ui_unit_month({}, { locale }) : m.ui_unit_months({}, { locale });
  return unit;
}

const COMPACT_THRESHOLDS = [
  { limit: 3_600_000, divisor: 60_000, unit: "m" },
  { limit: 86_400_000, divisor: 3_600_000, unit: "h" },
  { limit: 604_800_000, divisor: 86_400_000, unit: "d" },
  { limit: 2_592_000_000, divisor: 604_800_000, unit: "w" },
  { limit: 31_536_000_000, divisor: 2_592_000_000, unit: "mo" },
] as const;

/**
 * Renders the compact relative form for dense rows: `"now"` under a minute,
 * then `"5m"`, `"2h"`, `"3d"`, `"2w"`, `"4mo"`, `"1y"`. No `"ago"` suffix; a
 * future timestamp reads `"in 5m"`. Invalid ISO strings render the `—` sentinel.
 */
export function formatCompactRelativeTime(iso: string, now: number, locale = getLocale()): string {
  const target = parseIso(iso);
  if (target === null) return FALLBACK;

  const deltaMs = now - target;
  const absMs = Math.abs(deltaMs);
  if (absMs < 60_000) return m.ui_now({}, { locale });

  const unitFor = (): string => {
    for (const { limit, divisor, unit } of COMPACT_THRESHOLDS) {
      if (absMs < limit) {
        const count = Math.max(1, Math.floor(absMs / divisor));
        return `${count}${shortUnit(unit, count, locale)}`;
      }
    }
    return `${Math.floor(absMs / 31_536_000_000)}${m.ui_unit_year({}, { locale })}`;
  };
  return deltaMs < 0 ? m.ui_compact_future({ unitFor: unitFor() }, { locale }) : unitFor();
}

/**
 * Renders an absolute timestamp using the selected locale.
 * Invalid ISO strings render the `—` sentinel.
 */
export function formatAbsoluteTime(iso: string, locale = getLocale()): string {
  const target = parseIso(iso);
  if (target === null) return FALLBACK;
  return absoluteFormatter(locale).format(new Date(target));
}

export interface FormatDurationOptions {
  /**
   * Keep the second unit even when it is zero, zero-padded to two digits
   * ("12m 05s", "1h 00m"), so a ticking value keeps its width.
   */
  padded?: boolean;
  locale?: Locale;
}

/**
 * Formats a millisecond duration to its two largest non-zero units, including days.
 * Returns `"0s"` for non-positive or non-finite durations. `padded` keeps the
 * unit after the largest one, zero-padded.
 */
export function formatDuration(ms: number, options: FormatDurationOptions = {}): string {
  if (!Number.isFinite(ms) || ms <= 0) return "0s";
  const locale = options.locale ?? getLocale();
  const total = Math.floor(ms / 1_000);
  const days = Math.floor(total / 86_400);
  const hours = Math.floor((total % 86_400) / 3_600);
  const minutes = Math.floor((total % 3_600) / 60);
  const seconds = total % 60;
  // Humanized to two units max ("3d 2h", "5m 12s") — long raw chains like
  // "2176h 38m 26s" are banned product vocabulary.
  const units = [
    { value: days, suffix: "d" },
    { value: hours, suffix: "h" },
    { value: minutes, suffix: m.ui_unit_minute({}, { locale }) },
    { value: seconds, suffix: "s" },
  ];
  if (options.padded) {
    const lead = units.findIndex(unit => unit.value > 0);
    if (lead < 0) return "0s";
    const head = units[lead]!;
    const next = units[lead + 1];
    return next
      ? `${head.value.toLocaleString(locale)}${head.suffix} ${String(next.value).padStart(2, "0")}${next.suffix}`
      : `${head.value.toLocaleString(locale)}${head.suffix}`;
  }
  const formatted = units
    .filter(unit => unit.value > 0)
    .slice(0, 2)
    .map(unit => `${unit.value.toLocaleString(locale)}${unit.suffix}`);
  return formatted.join(" ") || "0s";
}

/** Sentinel string returned when an ISO input cannot be parsed. */
export const FORMAT_TIME_FALLBACK = FALLBACK;
