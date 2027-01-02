import type { Locale } from "@compozy/i18n";

export interface DurationOption {
  seconds: number;
  label: string;
}

/** Duration in plain words, in the largest unit that gives a whole number ("90 minutes"). */
export function describeSeconds(seconds: number, locale: Locale): string {
  const [amount, unit]: [number, string] =
    seconds % 3600 === 0
      ? [seconds / 3600, "hour"]
      : seconds % 60 === 0
        ? [seconds / 60, "minute"]
        : [seconds, "second"];
  return amount.toLocaleString(locale, {
    style: "unit",
    unit,
    unitDisplay: "long",
    useGrouping: false,
  });
}

export function durationOptions(seconds: readonly number[], locale: Locale): DurationOption[] {
  return seconds.map(value => ({ seconds: value, label: describeSeconds(value, locale) }));
}

/** The duration syntax that the daemon reads. */
export function secondsDuration(seconds: number): string {
  return `${seconds}s`;
}
