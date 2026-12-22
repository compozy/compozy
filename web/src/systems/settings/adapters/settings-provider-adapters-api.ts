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
  SettingsProviderAdaptersSection,
  SettingsUpdateProviderAdaptersRequest,
} from "../types";
import {
  SettingsApiError,
  settingsApiErrorFromResponse,
  throwSettingsSaveTransportError,
} from "./settings-api-error";

export async function getSettingsProviderAdapters(
  signal?: AbortSignal
): Promise<SettingsProviderAdaptersSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/provider-adapters", {
    signal,
  });
  const fallback = m.settings_providers_adapter_settings_load_failed({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(defaultApiErrorMessage(fallback, response, error), response.status);
  }
  return requireResponseData(data, response, fallback);
}

export async function updateSettingsProviderAdapters(
  body: SettingsUpdateProviderAdaptersRequest
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient
    .PATCH("/api/settings/provider-adapters", { body })
    .catch(throwSettingsSaveTransportError);
  const fallback = m.settings_providers_adapter_settings_save_failed({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(fallback, response, error);
  }
  return requireResponseData(data, response, fallback);
}
