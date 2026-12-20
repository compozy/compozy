import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  SettingsMutationResult,
  SettingsPersonaFilter,
  SettingsPersonaSection,
  SettingsUpdatePersonaRequest,
} from "../types";
import {
  SettingsApiError,
  settingsApiErrorFromResponse,
  throwSettingsSaveTransportError,
} from "./settings-api-error";
import { normalizeSettingsLayerFilter } from "./settings-layer-filter";

export async function getSettingsPersona(
  filter: SettingsPersonaFilter,
  signal?: AbortSignal
): Promise<SettingsPersonaSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/persona", {
    params: { query: normalizeSettingsLayerFilter(filter) },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_profile_defaults({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_profile_defaults({}, { locale: getLocale() })
  );
}

export async function updateSettingsPersona(
  body: SettingsUpdatePersonaRequest,
  filter: SettingsPersonaFilter,
  signal?: AbortSignal
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient
    .PATCH("/api/settings/persona", {
      body,
      params: { query: normalizeSettingsLayerFilter(filter) },
      signal,
    })
    .catch(throwSettingsSaveTransportError);
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(
      m.settings_forms_failed_to_update_profile_defaults({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_update_profile_defaults({}, { locale: getLocale() })
  );
}
