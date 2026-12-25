import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  ConfigApplyRecordsResponse,
  SettingsApplyRecordsFilter,
  SettingsApplyResponse,
  SettingsRestartResponse,
  SettingsRestartStatus,
} from "../types";
import { normalizeOptionalText, SettingsApiError } from "./settings-api-error";

function normalizeApplyRecordsFilter(filter: SettingsApplyRecordsFilter = {}) {
  return {
    status: filter.status,
    actor: normalizeOptionalText(filter.actor),
    limit: filter.limit,
  };
}

export async function triggerSettingsRestart(
  signal?: AbortSignal
): Promise<SettingsRestartResponse> {
  const { data, error, response } = await apiClient.POST("/api/settings/actions/restart", {
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_restart_compozyos({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_restart_compozyos({}, { locale: getLocale() })
  );
}

export async function reloadSettings(signal?: AbortSignal): Promise<SettingsApplyResponse> {
  const { data, error, response } = await apiClient.POST("/api/settings/reload", { signal });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_reload_settings({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_reload_settings({}, { locale: getLocale() })
  );
}

export async function listSettingsApplyRecords(
  filter: SettingsApplyRecordsFilter = {},
  signal?: AbortSignal
): Promise<ConfigApplyRecordsResponse> {
  const { data, error, response } = await apiClient.GET("/api/settings/apply", {
    params: { query: normalizeApplyRecordsFilter(filter) },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_config_apply_records({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_config_apply_records({}, { locale: getLocale() })
  );
}

export async function getSettingsRestartStatus(
  operationId: string,
  signal?: AbortSignal
): Promise<SettingsRestartStatus> {
  const { data, error, response } = await apiClient.GET(
    "/api/settings/actions/restart/{operation_id}",
    { params: { path: { operation_id: operationId } }, signal }
  );
  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new SettingsApiError(
        m.settings_forms_restart_operation_not_found_operation_id(
          { operation_id: operationId },
          { locale: getLocale() }
        ),
        404
      );
    }
    throw new SettingsApiError(
      defaultApiErrorMessage(
        m.settings_forms_failed_to_load_restart_status_for_operation_id(
          {
            operation_id: operationId,
          },
          { locale: getLocale() }
        ),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.settings_forms_failed_to_load_restart_status_for_operation_id(
      { operation_id: operationId },
      { locale: getLocale() }
    )
  );
}

export const OBSERVABILITY_LOG_TAIL_PATH = "/api/settings/observability/log-tail" as const;

export function settingsObservabilityLogTailPath(): string {
  return OBSERVABILITY_LOG_TAIL_PATH;
}
