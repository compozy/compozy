import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  RolesStatusResponse,
  SettingsMutationResult,
  SettingsRolesSection,
  SettingsUpdateRolesRequest,
} from "../types";
import {
  SettingsApiError,
  settingsApiErrorFromResponse,
  throwSettingsSaveTransportError,
} from "./settings-api-error";

/**
 * Read-only effective role projection (`GET /api/roles`), resolved at global
 * scope. Drives resolution mode, badges, provenance, diagnostics, and the
 * null/"resolves at invocation" affordances — never the editable draft.
 */
export async function getRolesStatus(signal?: AbortSignal): Promise<RolesStatusResponse> {
  const { data, error, response } = await apiClient.GET("/api/roles", { signal });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_providers_failed_to_load_roles({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_providers_failed_to_load_roles({}, { locale: getLocale() })
  );
}

/** Editable `[roles]` settings section (`GET /api/settings/roles`) — the draft source. */
export async function getSettingsRoles(signal?: AbortSignal): Promise<SettingsRolesSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/roles", { signal });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_providers_failed_to_load_roles_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_providers_failed_to_load_roles_settings({}, { locale: getLocale() })
  );
}

/** Apply the full `[roles]` section through the typed Settings config plane. */
export async function updateSettingsRoles(
  body: SettingsUpdateRolesRequest,
  signal?: AbortSignal
): Promise<SettingsMutationResult> {
  const { data, error, response } = await apiClient
    .PATCH("/api/settings/roles", {
      body,
      signal,
    })
    .catch(throwSettingsSaveTransportError);
  if (apiRequestFailed(response, error)) {
    throw settingsApiErrorFromResponse(
      m.settings_providers_failed_to_update_roles_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_providers_failed_to_update_roles_settings({}, { locale: getLocale() })
  );
}
