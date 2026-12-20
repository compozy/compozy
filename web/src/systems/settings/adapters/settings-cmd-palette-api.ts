import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  SettingsCmdPaletteFilter,
  SettingsCmdPaletteSection,
  SettingsUpdateCmdPaletteFilter,
  SettingsUpdateCmdPaletteRequest,
} from "../types";
import { SettingsApiError, settingsApiErrorFromResponse } from "./settings-api-error";
import { normalizeSettingsLayerFilter } from "./settings-layer-filter";

function normalizeSettingsCmdPaletteFilter(
  filter: SettingsCmdPaletteFilter | SettingsUpdateCmdPaletteFilter = {}
) {
  return normalizeSettingsLayerFilter(filter);
}

export async function getSettingsCmdPalette(
  filter: SettingsCmdPaletteFilter = {},
  signal?: AbortSignal
): Promise<SettingsCmdPaletteSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/cmd-palette", {
    params: { query: normalizeSettingsCmdPaletteFilter(filter) },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_command_palette_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_command_palette_settings({}, { locale: getLocale() })
  );
}

export async function updateSettingsCmdPalette(
  body: SettingsUpdateCmdPaletteRequest,
  filter: SettingsUpdateCmdPaletteFilter = {},
  signal?: AbortSignal
): Promise<SettingsCmdPaletteSection> {
  const { data, error, response } = await apiClient.PATCH("/api/settings/cmd-palette", {
    body,
    params: { query: normalizeSettingsCmdPaletteFilter(filter) },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(
      m.settings_forms_failed_to_update_command_palette_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_update_command_palette_settings({}, { locale: getLocale() })
  );
}
