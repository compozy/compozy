import * as m from "@compozy/i18n/messages/agent";
/** Absent overridable scalar → muted "Default" (never em dash). */
export function formatAbsentOverride(value: string | null | undefined): string {
  const trimmed = value?.trim() ?? "";
  return trimmed.length > 0 ? trimmed : m.agent_default();
}

/** Absent list → muted "None". */
export function formatAbsentList(count: number): string {
  return count > 0 ? String(count) : m.agent_none();
}

export function formatAbsentListLabels(labels: readonly string[]): string {
  if (labels.length === 0) return m.agent_none();
  return labels.join(" · ");
}
