import * as m from "@compozy/i18n/messages/vault";
import { useLocale } from "@compozy/i18n/react";
import { ListFilter } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";
import { FiltersWithSearch, type Filter } from "@compozy/ui";

import type { VaultNamespaceFilter } from "../lib/vault-route-search";
import {
  applyVaultFilterChips,
  buildVaultFilterFields,
  vaultFiltersToChips,
} from "../lib/vault-list-filters";

export interface VaultListFiltersProps {
  namespace: VaultNamespaceFilter;
  onNamespaceChange: (next: VaultNamespaceFilter) => void;
}

/**
 * Vault namespace filter chip bar for composition inside ListingToolbar.Filters.
 * Drives the server-side `namespace` query param (one chip, AND-combined with
 * the prefix search).
 */
export function VaultListFilters({ namespace, onNamespaceChange }: VaultListFiltersProps) {
  const locale = useLocale();

  const fields = buildVaultFilterFields(locale);
  const chips = vaultFiltersToChips({ namespace });

  const handleFiltersChange = (next: Filter<string>[]) => {
    applyVaultFilterChips(next, { onNamespaceChange });
  };

  return (
    <FiltersWithSearch<string>
      allowMultiple={false}
      data-testid="vault-list-filters"
      fields={fields}
      filters={chips}
      onChange={handleFiltersChange}
      size="sm"
      trigger={
        <Button
          aria-label={m.vault_add_filter({}, { locale })}
          data-testid="vault-list-filters-add"
          size="sm"
          type="button"
          variant="ghost"
        >
          <ListFilter aria-hidden="true" />
          {m.vault_filter({}, { locale })}
        </Button>
      }
    />
  );
}
