import { foldSearchText, searchTextIncludes } from "@compozy/ui";
import type { SettingsProviderEntry } from "../types";
import { deriveProviderStateLabel, type ProviderStateLabel } from "./provider-state";

export interface ProviderFilterState {
  statusFilter: ProviderStateLabel | null;
  nameQuery: string;
}

export const DEFAULT_PROVIDER_FILTERS: ProviderFilterState = {
  statusFilter: null,
  nameQuery: "",
};

export function applyProviderFilters(
  providers: SettingsProviderEntry[],
  state: ProviderFilterState
): SettingsProviderEntry[] {
  const query = foldSearchText(state.nameQuery.trim());
  return providers.filter(provider => {
    if (query.length > 0 && !providerMatchesQuery(provider, query)) return false;
    return !state.statusFilter || deriveProviderStateLabel(provider) === state.statusFilter;
  });
}

function providerMatchesQuery(provider: SettingsProviderEntry, query: string): boolean {
  return [provider.name, provider.settings.display_name ?? ""].some(text =>
    searchTextIncludes(text, query)
  );
}
