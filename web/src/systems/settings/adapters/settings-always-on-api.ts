import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import { apiClient, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { SettingsAlwaysOnSection, SettingsUpdateAlwaysOnRequest } from "../types";
import {
  settingsApiErrorFromResponse,
  throwSettingsSaveTransportError,
} from "./settings-api-error";

export async function getAlwaysOnSettings(signal?: AbortSignal): Promise<SettingsAlwaysOnSection> {
  const { data, response, error } = await apiClient.GET("/api/settings/always-on", { signal });
  const message = m.settings_forms_ao_load({}, { locale: getLocale() });
  if (apiRequestFailed(response, error))
    throw settingsApiErrorFromResponse(message, response, error);
  return requireResponseData(data, response, message);
}

export async function updateAlwaysOnSettings(body: SettingsUpdateAlwaysOnRequest) {
  const { data, response, error } = await apiClient
    .PATCH("/api/settings/always-on", { body })
    .catch(throwSettingsSaveTransportError);
  const message = m.settings_forms_ao_save({}, { locale: getLocale() });
  if (apiRequestFailed(response, error))
    throw settingsApiErrorFromResponse(message, response, error);
  return requireResponseData(data, response, message);
}
