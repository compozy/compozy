import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
const DURATION_UNITS_MS: Readonly<Record<string, number>> = {
  ns: 1 / 1_000_000,
  us: 1 / 1_000,
  µs: 1 / 1_000,
  μs: 1 / 1_000,
  ms: 1,
  s: 1_000,
  m: 60_000,
  h: 3_600_000,
};

const DURATION_SEGMENT = /(?:\d+(?:\.\d*)?|\.\d+)(ns|us|µs|μs|ms|s|m|h)/gy;

/** Parses the Go duration syntax accepted by terminal settings. Zero is a duration. */
function parseDurationMilliseconds(value: string): number | undefined {
  if (value === "") return undefined;
  let offset = 0;
  let total = 0;
  DURATION_SEGMENT.lastIndex = 0;
  for (const match of value.matchAll(DURATION_SEGMENT)) {
    if (match.index !== offset) return undefined;
    offset += match[0].length;
    total += Number.parseFloat(match[0]) * DURATION_UNITS_MS[match[1]];
  }
  return offset === value.length ? total : undefined;
}

export function parsePositiveDurationMilliseconds(value: string | undefined): number | undefined {
  const parsed = value === undefined ? undefined : parseDurationMilliseconds(value);
  return parsed === undefined || parsed === 0 ? undefined : parsed;
}

export function validatePositiveDuration(
  value: string,
  locale: Locale = getLocale()
): string | null {
  return parsePositiveDurationMilliseconds(value) === undefined
    ? m.settings_forms_enter_a_positive_duration_such_as_15m_or({}, { locale })
    : null;
}

/** For a key where zero turns the behavior off. */
export function validateDurationOrZero(value: string, locale: Locale = getLocale()): string | null {
  return parseDurationMilliseconds(value) === undefined
    ? m.settings_forms_enter_a_duration_or_zero({}, { locale })
    : null;
}
