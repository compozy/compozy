import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import type { ComputerId } from "@/lib/computer-scope";
import {
  apiClientFor,
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  SettingsMCPAuthBeginRequest,
  SettingsMCPAuthBeginResponse,
  SettingsMCPAuthExchangeRequest,
  SettingsMCPAuthFilter,
  SettingsMCPAuthStatusResponse,
} from "../types";
import { normalizeOptionalText, SettingsApiError } from "./settings-api-error";
import { normalizeSettingsLayerFilter } from "./settings-layer-filter";

function normalizeMCPAuthFilter(filter: SettingsMCPAuthFilter) {
  return { ...normalizeSettingsLayerFilter(filter), owner: normalizeOptionalText(filter.owner) };
}

export async function beginSettingsMCPAuth(
  name: string,
  filter: SettingsMCPAuthFilter,
  body: SettingsMCPAuthBeginRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SettingsMCPAuthBeginResponse> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/settings/mcp-servers/{name}/auth/begin",
    { params: { path: { name }, query: normalizeMCPAuthFilter(filter) }, body, signal }
  );

  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_mcp_failed_to_begin_authorization_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.settings_mcp_failed_to_begin_authorization_for_name({ name }, { locale: getLocale() })
  );
}

export async function exchangeSettingsMCPAuth(
  name: string,
  filter: SettingsMCPAuthFilter,
  body: SettingsMCPAuthExchangeRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SettingsMCPAuthStatusResponse> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/settings/mcp-servers/{name}/auth/exchange",
    { params: { path: { name }, query: normalizeMCPAuthFilter(filter) }, body, signal }
  );

  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_mcp_failed_to_complete_authorization_for_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.settings_mcp_failed_to_complete_authorization_for_name({ name }, { locale: getLocale() })
  );
}

export async function logoutSettingsMCPAuth(
  name: string,
  filter: SettingsMCPAuthFilter,
  signal?: AbortSignal
): Promise<SettingsMCPAuthStatusResponse> {
  const { data, error, response } = await apiClient.POST(
    "/api/settings/mcp-servers/{name}/auth/logout",
    { params: { path: { name }, query: normalizeMCPAuthFilter(filter) }, signal }
  );

  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_mcp_failed_to_sign_out_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.settings_mcp_failed_to_sign_out_name({ name }, { locale: getLocale() })
  );
}
