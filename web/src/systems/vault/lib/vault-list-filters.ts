import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/vault";
import type { Filter, FilterFieldsConfig } from "@compozy/ui";

import { parseVaultNamespaceFilter, type VaultNamespaceFilter } from "./vault-route-search";
import { VAULT_NAMESPACES } from "../types";

export interface VaultFilterState {
  namespace: VaultNamespaceFilter;
}

export interface VaultFilterHandlers {
  onNamespaceChange: (next: VaultNamespaceFilter) => void;
}

/**
 * reui `<Filters>` field config for the vault listing toolbar. The daemon
 * filters by namespace server-side, so the chip's value maps straight to the
 * `namespace` query param — no client-side re-filtering.
 */
export function buildVaultFilterFields(locale: Locale = getLocale()): FilterFieldsConfig<string> {
  return [
    {
      key: "namespace",
      label: m.vault_namespace({}, { locale }),
      type: "select",
      options: VAULT_NAMESPACES.map(value => ({ value, label: value })),
    },
  ];
}

export function vaultFiltersToChips(state: VaultFilterState): Filter<string>[] {
  if (state.namespace === "all") {
    return [];
  }
  return [
    {
      id: "vault-filter-namespace",
      field: "namespace",
      operator: "is",
      values: [state.namespace],
    },
  ];
}

export function applyVaultFilterChips(
  chips: Filter<string>[],
  handlers: VaultFilterHandlers
): void {
  const value = chips.find(chip => chip.field === "namespace")?.values[0];
  handlers.onNamespaceChange(parseVaultNamespaceFilter(value) ?? "all");
}
