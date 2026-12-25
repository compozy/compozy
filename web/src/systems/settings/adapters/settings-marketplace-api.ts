import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import type {
  SettingsMarketplaceSection,
  SettingsUpdateMarketplaceRequest,
  SettingsMutationResult,
} from "../types";
import { SettingsApiError, settingsApiErrorFromResponse } from "./settings-api-error";

export async function getSettingsMarketplace(
  signal?: AbortSignal
): Promise<SettingsMarketplaceSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/marketplace", { signal });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_marketplace_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_marketplace_settings({}, { locale: getLocale() })
  );
}

export async function updateSettingsMarketplace(
  body: SettingsUpdateMarketplaceRequest,
  signal?: AbortSignal
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient.PATCH("/api/settings/marketplace", {
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(
      m.settings_forms_failed_to_update_marketplace_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_update_marketplace_settings({}, { locale: getLocale() })
  );
}
