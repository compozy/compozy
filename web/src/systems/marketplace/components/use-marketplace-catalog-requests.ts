import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";

import {
  extensionUpdateScope,
  extensionsListOptions,
  type useExtensionInstanceScope,
} from "@/systems/extensions";

import { marketplaceOriginKey } from "../lib/marketplace-installed-view";
import { marketplaceCatalogEntryOptions } from "../lib/query-options";
import type { MarketplaceCatalogListing } from "../types";
import { installedName } from "./marketplace-action-requests";

/** Read the current inventory and catalog for the selected installation destination. */
export function useMarketplaceCatalogRequests(
  destination: ReturnType<typeof useExtensionInstanceScope>
) {
  const locale = useLocale();
  const queryClient = useQueryClient();

  const catalogUpdateRequest = async (
    entry: MarketplaceCatalogListing,
    allowUnverified: boolean
  ) => {
    const name = installedName(entry, locale);
    const inventory = await queryClient.fetchQuery({
      ...extensionsListOptions(destination),
      staleTime: 0,
    });
    const extension = inventory.find(item => item.name === name);
    if (!extension)
      throw new Error(
        m.marketplace_installed_identity_is_unavailable_for_name({ name: entry.name }, { locale })
      );
    return {
      name,
      body: {
        ...extensionUpdateScope(extension),
        allow_unverified: allowUnverified,
        version: entry.version,
      },
    };
  };

  const refreshInstallableEntry = async (previous: MarketplaceCatalogListing) => {
    const options = marketplaceCatalogEntryOptions({
      entryId: previous.entry_id,
      source: previous.source,
      profileName: destination.profileName,
      workspaceId: destination.workspaceId,
    });
    await queryClient.cancelQueries({ queryKey: options.queryKey, exact: true });
    const { entry } = await queryClient.fetchQuery({ ...options, staleTime: 0 });
    if (marketplaceOriginKey(entry) !== marketplaceOriginKey(previous)) {
      throw new Error(
        m.marketplace_the_catalog_entry_now_belongs_to_another_origin({}, { locale })
      );
    }
    if (entry.name_conflict || entry.trust?.decision === "blocked" || entry.installable === false) {
      throw new Error(
        entry.install_blocker ||
          m.marketplace_this_extension_can_no_longer_be_installed({}, { locale })
      );
    }
    return entry;
  };
  return { catalogUpdateRequest, refreshInstallableEntry };
}
