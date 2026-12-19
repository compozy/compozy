import * as m from "@compozy/i18n/messages/marketplace";
import { apiClient, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import { marketplaceApiError } from "./marketplace-api-error";
import type {
  ExtensionBatchUpdateRequest,
  ExtensionBatchUpdateResponse,
  ExtensionInstallRequest,
  ExtensionInstallResponse,
  MarketplaceRefreshResponse,
} from "../types";

export async function refreshMarketplaceCatalog(
  signal?: AbortSignal
): Promise<MarketplaceRefreshResponse> {
  const { data, error, response } = await apiClient.POST("/api/marketplace/refresh", {
    signal,
  });

  if (apiRequestFailed(response, error)) {
    throw marketplaceApiError(m.marketplace_failed_to_refresh_the_marketplace(), response, error);
  }

  return requireResponseData(data, response, m.marketplace_failed_to_refresh_the_marketplace());
}

export async function installMarketplaceExtension(
  body: ExtensionInstallRequest,
  signal?: AbortSignal
): Promise<ExtensionInstallResponse> {
  const { data, error, response } = await apiClient.POST("/api/extensions", { body, signal });

  if (apiRequestFailed(response, error)) {
    throw marketplaceApiError(m.marketplace_failed_to_install_the_extension(), response, error);
  }

  return requireResponseData(data, response, m.marketplace_failed_to_install_the_extension());
}

export async function updateMarketplaceExtensions(
  body: ExtensionBatchUpdateRequest,
  signal?: AbortSignal
): Promise<ExtensionBatchUpdateResponse> {
  const { data, error, response } = await apiClient.POST("/api/extensions/update", {
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw marketplaceApiError(m.marketplace_failed_to_update_extensions(), response, error);
  }
  return requireResponseData(data, response, m.marketplace_failed_to_update_extensions());
}
