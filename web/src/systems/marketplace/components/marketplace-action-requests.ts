import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { toast } from "@compozy/ui";

import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import {
  extensionUpdateScope,
  extensionsListOptions,
  type useExtensionInstanceScope,
} from "@/systems/extensions";
import { marketplaceCatalogEntryOptions } from "../lib/query-options";
import { marketplaceOriginKey } from "../lib/marketplace-installed-view";

import type { ExtensionInstallRequest, MarketplaceCatalogListing } from "../types";
import {
  formatMarketplaceVersion,
  marketplaceDependenciesInstalled,
  marketplaceEntrySlug,
  marketplaceErrorCode,
  marketplaceErrorMessage,
} from "./marketplace-ui";

export function installedName(entry: MarketplaceCatalogListing, locale = getLocale()): string {
  if (!entry.installed_name) {
    throw new Error(
      m.marketplace_installed_identity_is_unavailable_for_name({ name: entry.name }, { locale })
    );
  }
  return entry.installed_name;
}

/** Use the listed source and digest for this catalog acquisition. */
export function catalogInstallRequest(
  entry: MarketplaceCatalogListing,
  allowUnverified: boolean,
  destination: ReturnType<typeof useExtensionInstanceScope>
): ExtensionInstallRequest {
  return {
    profile: destination.profileName,
    scope: destination.workspaceId ? "workspace" : "global",
    ...(destination.workspaceId ? { workspace_id: destination.workspaceId } : {}),
    allow_unverified: allowUnverified,
    enable: true,
    expected_digest: entry.digest_sha256,
    ref: marketplaceEntrySlug(entry),
    // Catalog Add never overwrites an installed package; it adds an attachment.
    replace: false,
    source: entry.source_ref === "catalog:compozy" ? "curated" : "marketplace",
    version: entry.version,
  };
}

/** The destination an install request names, as the enable-failure cache scopes it. */
export function installRequestScope(request: ExtensionInstallRequest) {
  return { profileName: request.profile, workspaceId: request.workspace_id ?? null };
}

export function updatedToast(name: string, version: string | null | undefined) {
  const display = formatMarketplaceVersion(version);
  toast.success(
    display
      ? m.marketplace_name_updated_to_display({ name, display })
      : m.marketplace_name_updated({ name })
  );
}

/** A failed install still names the dependencies it completed, since they stay installed. */
export function reportFailure(error: unknown, fallback: string, locale = getLocale()) {
  const message = marketplaceErrorMessage(error, fallback);
  const installed = marketplaceDependenciesInstalled(error);
  const details = [
    installed.length > 0
      ? m.marketplace_installed_first_value({ value: installed.join(", ") }, { locale })
      : "",
    marketplaceErrorCode(error) ?? "",
  ].filter(Boolean);
  if (details.length > 0) toast.error(message, { description: details.join(" · ") });
  else toast.error(message);
}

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
