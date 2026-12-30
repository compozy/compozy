import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { localeFormatter } from "@compozy/ui";

import type { ProviderUsageAmount, ProviderUsageTarget, ProviderUsageWindow } from "../types";

import { formatDuration, parseTime } from "./format";

const SECOND_MS = 1_000;
const MINUTE_MS = 60 * SECOND_MS;
const HOUR_MS = 60 * MINUTE_MS;
const DAY_MS = 24 * HOUR_MS;
const SESSION_HOURS = 5;

/** The two periods the panel can show; a limit can also have another period, or none. */
export type ProviderUsagePeriod = "week" | "session";
export type ProviderUsageLimitPeriod = ProviderUsagePeriod | "day" | "month";

export type ProviderUsageLimitTone = "success" | "warning" | "destructive";

/** One limit of a sign-in, in quota that is left. */
export interface ProviderUsageLimit {
  id: string;
  /** The model or group this limit is for; empty when it is for the whole sign-in. */
  scope: string;
  /** The provider's own name for a limit without a known period. */
  label: string;
  period: ProviderUsageLimitPeriod | null;
  durationMs: number | null;
  /** Percent left, from 0 to 100; `null` when the provider gave no number. */
  remaining: number | null;
  resetsAt: number | null;
  /** The provider's own words, when it gives them in place of a time. */
  resetText: string;
  used: ProviderUsageAmount | null;
  limit: ProviderUsageAmount | null;
}

export interface KnownProviderUsageLimit extends ProviderUsageLimit {
  remaining: number;
}

/**
 * The daemon's names for a limit of the whole sign-in: a period, the rolling hours of OpenCode, or
 * "Usage" for another duration. The rest of a label names the model or group.
 */
const WHOLE_SIGN_IN_LABELS = new Set([
  "Session",
  "Daily",
  "Weekly",
  "Monthly",
  "Rolling (5 hours)",
  "Usage",
]);

function periodOfDuration(durationMs: number): ProviderUsageLimitPeriod | null {
  if (durationMs < 20 * HOUR_MS) return "session";
  if (durationMs <= 28 * HOUR_MS) return "day";
  if (durationMs >= 6 * DAY_MS && durationMs <= 8 * DAY_MS) return "week";
  return durationMs >= 27 * DAY_MS && durationMs <= 32 * DAY_MS ? "month" : null;
}

function limitPeriod(window: ProviderUsageWindow): ProviderUsageLimitPeriod | null {
  switch (window.kind) {
    case "session":
      return "session";
    case "daily":
      return "day";
    case "weekly":
      return "week";
    case "monthly":
      return "month";
  }
  if (window.duration_seconds) return periodOfDuration(window.duration_seconds * 1_000);
  // Window IDs are stable: a model window without a duration names its period there.
  const words = window.id.split(/[:_]/);
  if (words.includes("weekly")) return "week";
  return words.includes("session") ? "session" : null;
}

/** Percent left of a used percent; the provider can report above 100. */
export function remainingPercent(usedPercent: number | null): number | null {
  if (usedPercent === null || !Number.isFinite(usedPercent)) return null;
  return Math.min(100, Math.max(0, 100 - usedPercent));
}

export function toProviderUsageLimit(window: ProviderUsageWindow): ProviderUsageLimit {
  const period = limitPeriod(window);
  const words = window.label.split(" · ");
  const scope = words.filter(word => !WHOLE_SIGN_IN_LABELS.has(word)).join(" · ");
  return {
    id: window.id,
    scope,
    label: window.label,
    period,
    durationMs: window.duration_seconds ? window.duration_seconds * 1_000 : null,
    remaining: remainingPercent(window.used_percent),
    resetsAt: parseTime(window.resets_at),
    resetText: window.reset_text.trim(),
    used: window.used,
    limit: window.limit,
  };
}

export function hasKnownRemaining(limit: ProviderUsageLimit): limit is KnownProviderUsageLimit {
  return limit.remaining !== null;
}

/** The limit that ends first: the least quota left, ties to the earliest reset. */
export function tightestLimit(
  limits: readonly ProviderUsageLimit[]
): KnownProviderUsageLimit | null {
  const resetOf = (limit: ProviderUsageLimit) => limit.resetsAt ?? Number.POSITIVE_INFINITY;
  return limits.reduce<KnownProviderUsageLimit | null>((tightest, limit) => {
    if (!hasKnownRemaining(limit)) return tightest;
    if (tightest === null || limit.remaining < tightest.remaining) return limit;
    if (limit.remaining > tightest.remaining) return tightest;
    return resetOf(limit) < resetOf(tightest) ? limit : tightest;
  }, null);
}

/** The limit a row shows: the one of the period, else the sign-in's own first known limit. */
export function limitForPeriod(
  limits: readonly ProviderUsageLimit[],
  period: ProviderUsagePeriod
): ProviderUsageLimit | null {
  return (
    limits.find(limit => limit.period === period) ??
    limits.find(hasKnownRemaining) ??
    limits[0] ??
    null
  );
}

/** 10 percent or less is almost out, 35 percent or less is low. */
export function limitTone(remaining: number): ProviderUsageLimitTone {
  if (remaining <= 10) return "destructive";
  if (remaining <= 35) return "warning";
  return "success";
}

const TONE_INK: Record<ProviderUsageLimitTone, string> = {
  success: "text-success",
  warning: "text-warning",
  destructive: "text-destructive",
};

/** The ink of a remaining percent; an old or unknown number has no tone. */
export function limitInk(remaining: number | null, stale: boolean): string {
  return stale || remaining === null ? "text-muted-foreground" : TONE_INK[limitTone(remaining)];
}

const percentFormat = localeFormatter(Intl.NumberFormat, { style: "percent" });
const longHours = localeFormatter(Intl.NumberFormat, {
  style: "unit",
  unit: "hour",
  unitDisplay: "long",
});
const longSeconds = localeFormatter(Intl.NumberFormat, {
  style: "unit",
  unit: "second",
  unitDisplay: "long",
});

/** "28%", "<1%" for a rest that is not zero, "Unknown" without a number. */
export function formatRemaining(remaining: number | null, locale: Locale = getLocale()): string {
  if (remaining === null) return m.web_core_usage_unknown_short({}, { locale });
  const percent = percentFormat(locale);
  if (remaining > 0 && remaining < 1) return `<${percent.format(0.01)}`;
  // A limit in use never rounds up to a full one.
  const whole = remaining < 100 ? Math.min(99, Math.round(remaining)) : 100;
  return percent.format(whole / 100);
}

/** "28% left", for a name that must say what the number means. */
export function formatRemainingLeft(
  remaining: number | null,
  locale: Locale = getLocale()
): string {
  const percent = formatRemaining(remaining, locale);
  return remaining === null ? percent : m.web_core_usage_left({ value: percent }, { locale });
}

/** What the panel calls its short period. A provider's own session can differ, and says so. */
export function sessionPeriodName(locale: Locale): string {
  return longHours(locale).format(SESSION_HOURS);
}

function sessionName(durationMs: number | null, locale: Locale): string {
  if (durationMs === null) return m.web_core_usage_session({}, { locale });
  if (durationMs % HOUR_MS === 0) return longHours(locale).format(durationMs / HOUR_MS);
  if (durationMs < MINUTE_MS) return longSeconds(locale).format(durationMs / SECOND_MS);
  return formatDuration(Math.round(durationMs / MINUTE_MS), locale);
}

function periodName(limit: ProviderUsageLimit, locale: Locale): string {
  switch (limit.period) {
    case "week":
      return m.web_core_usage_weekly({}, { locale });
    case "session":
      return sessionName(limit.durationMs, locale);
    case "day":
      return m.web_core_usage_daily({}, { locale });
    case "month":
      return m.web_core_usage_monthly({}, { locale });
    case null:
      return limit.label;
  }
}

/** What stands in place of a limit that the sign-in does not have. */
export function noLimitText(
  limits: readonly ProviderUsageLimit[],
  period: ProviderUsagePeriod,
  locale: Locale
): string {
  if (limits.length === 0) return m.web_core_usage_no_reading({}, { locale });
  return period === "week"
    ? m.web_core_usage_no_weekly_window({}, { locale })
    : m.web_core_usage_no_session_window({}, { locale });
}

/** "Weekly", "5 hours", or the model or group that has its own limit ("Opus"). */
export function limitName(limit: ProviderUsageLimit, locale: Locale = getLocale()): string {
  return limit.scope || periodName(limit, locale);
}

/** The name, with its period when another limit of the sign-in has the same one. */
export function distinctLimitName(
  limit: ProviderUsageLimit,
  limits: readonly ProviderUsageLimit[],
  locale: Locale = getLocale()
): string {
  const name = limitName(limit, locale);
  const repeated = limits.some(other => other.id !== limit.id && limitName(other, locale) === name);
  return repeated && limit.scope
    ? `${name} · ${periodName(limit, locale).toLocaleLowerCase(locale)}`
    : name;
}

/** The limits of a target that has numbers to show. */
export function targetLimits(target: ProviderUsageTarget): ProviderUsageLimit[] {
  return target.windows.map(toProviderUsageLimit);
}
