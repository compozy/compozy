import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
/** Absent overridable scalar → muted "Default" (never em dash). */
export function formatAbsentOverride(
  value: string | null | undefined,
  locale: Locale = getLocale()
): string {
  const trimmed = value?.trim() ?? "";
  return trimmed.length > 0 ? trimmed : m.agent_default({}, { locale });
}

/** Absent list → muted "None". */
export function formatAbsentList(count: number, locale: Locale = getLocale()): string {
  return count > 0 ? String(count) : m.agent_none({}, { locale });
}

export function formatAbsentListLabels(
  labels: readonly string[],
  locale: Locale = getLocale()
): string {
  if (labels.length === 0) return m.agent_none({}, { locale });
  return labels.join(" · ");
}
