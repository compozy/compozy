import type { AutomationRunHistoryFilter } from "../types";

export function normalizeOptionalText(value?: string | null): string | undefined {
  if (typeof value !== "string") {
    return undefined;
  }

  const normalized = value.trim();
  return normalized === "" ? undefined : normalized;
}

export function normalizeRunFilters(
  filters: AutomationRunHistoryFilter = {}
): AutomationRunHistoryFilter {
  return {
    status: filters.status,
    since: normalizeOptionalText(filters.since),
    until: normalizeOptionalText(filters.until),
    limit: filters.limit,
    profile: normalizeOptionalText(filters.profile),
    all_profiles: filters.all_profiles,
  };
}
