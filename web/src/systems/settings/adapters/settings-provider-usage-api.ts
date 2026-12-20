import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  SettingsMutationResult,
  SettingsProviderUsageSection,
  SettingsUpdateProviderUsageRequest,
} from "../types";
import {
  SettingsApiError,
  settingsApiErrorFromResponse,
  throwSettingsSaveTransportError,
} from "./settings-api-error";

export async function getSettingsProviderUsage(
  signal?: AbortSignal
): Promise<SettingsProviderUsageSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/provider-usage", {
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_providers_failed_to_load_provider_usage_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_providers_failed_to_load_provider_usage_settings({}, { locale: getLocale() })
  );
}

/**
 * Saves the machine-wide section. `collectionProfile` names the profile whose
 * Claude collection a Keychain consent change starts; it scopes nothing else.
 */
export async function updateSettingsProviderUsage(
  body: SettingsUpdateProviderUsageRequest,
  collectionProfile: string,
  signal?: AbortSignal
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient
    .PATCH("/api/settings/provider-usage", {
      body,
      params: { query: { collection_profile: collectionProfile } },
      signal,
    })
    .catch(throwSettingsSaveTransportError);
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(
      m.settings_providers_failed_to_update_provider_usage_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_providers_failed_to_update_provider_usage_settings({}, { locale: getLocale() })
  );
}
