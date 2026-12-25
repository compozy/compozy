import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { apiClient, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import { marketplaceApiError, MarketplaceApiError } from "./marketplace-api-error";
import type {
  MarketplaceCatalogPageOptions,
  MarketplaceCatalogResponse,
  MarketplaceCatalogEntryOptions,
  MarketplaceCatalogEntryResponse,
  MarketplaceCatalogQuery,
  MarketplaceCatalogEntryQuery,
  MarketplaceSectionsOptions,
  MarketplaceSectionsQuery,
  MarketplaceSectionsResponse,
} from "../types";

export { MarketplaceApiError };

function normalizeOptionalText(value?: string | null): string | undefined {
  const normalized = value?.trim();
  return normalized === "" ? undefined : normalized;
}

function scopeQuery(workspaceId?: string | null) {
  const normalizedWorkspaceId = normalizeOptionalText(workspaceId);
  return normalizedWorkspaceId
    ? ({ scope: "workspace", workspace_id: normalizedWorkspaceId } as const)
    : ({ scope: "global" } as const);
}

export async function browseMarketplace(
  options: MarketplaceCatalogPageOptions = {},
  signal?: AbortSignal
): Promise<MarketplaceCatalogResponse> {
  const query: MarketplaceCatalogQuery = {
    q: normalizeOptionalText(options.q),
    category: normalizeOptionalText(options.category),
    limit: options.limit,
    cursor: normalizeOptionalText(options.cursor),
    profile: normalizeOptionalText(options.profileName),
    ...scopeQuery(options.workspaceId),
  };
  const { data, error, response } = await apiClient.GET("/api/marketplace", {
    params: { query },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw marketplaceApiError(
      m.marketplace_failed_to_load_the_marketplace({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.marketplace_failed_to_load_the_marketplace({}, { locale: getLocale() })
  );
}

/** Browse home: Featured then non-empty categories, grouped and counted by the daemon. */
export async function getMarketplaceSections(
  options: MarketplaceSectionsOptions = {},
  signal?: AbortSignal
): Promise<MarketplaceSectionsResponse> {
  const query: MarketplaceSectionsQuery = {
    q: normalizeOptionalText(options.q),
    per_section: options.perSection,
    profile: normalizeOptionalText(options.profileName),
    ...scopeQuery(options.workspaceId),
  };
  const { data, error, response } = await apiClient.GET("/api/marketplace/sections", {
    params: { query },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw marketplaceApiError(
      m.marketplace_failed_to_load_the_marketplace({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.marketplace_failed_to_load_the_marketplace({}, { locale: getLocale() })
  );
}

export async function getMarketplaceCatalogEntry(
  options: MarketplaceCatalogEntryOptions,
  signal?: AbortSignal
): Promise<MarketplaceCatalogEntryResponse> {
  const query: MarketplaceCatalogEntryQuery = {
    source: normalizeOptionalText(options.source),
    installed_name: normalizeOptionalText(options.installedName),
    profile: normalizeOptionalText(options.profileName),
    ...scopeQuery(options.workspaceId),
  };
  const { data, error, response } = await apiClient.GET("/api/marketplace/entries/{entry_id}", {
    params: { path: { entry_id: options.entryId.trim() }, query },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw marketplaceApiError(
      m.marketplace_failed_to_load_the_marketplace_entry({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.marketplace_failed_to_load_the_marketplace_entry({}, { locale: getLocale() })
  );
}
