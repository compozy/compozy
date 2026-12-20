import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import type { ProfileScopeParams } from "@/systems/profiles";

import type { ActivityFilter } from "../lib/activity-view";
import { ACTIVITY_WINDOW_DAYS } from "../lib/activity-view";
import { DashboardApiError } from "./dashboard-api-errors";

function auditQuery(filter: ActivityFilter, profile: ProfileScopeParams) {
  return {
    days: String(ACTIVITY_WINDOW_DAYS),
    ...(filter === "unattended" ? { unattended: true } : {}),
    ...profile,
  };
}

export async function fetchPermissionRollup(
  filter: ActivityFilter,
  profile: ProfileScopeParams,
  signal?: AbortSignal
) {
  const { data, error, response } = await apiClient.GET("/api/permissions/rollup", {
    params: { query: auditQuery(filter, profile) },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new DashboardApiError(
      defaultApiErrorMessage(
        m.dashboard_failed_to_fetch_activity_totals({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.dashboard_failed_to_fetch_activity_totals({}, { locale: getLocale() })
  );
}

export async function fetchPermissionEntries(
  filter: ActivityFilter,
  profile: ProfileScopeParams,
  signal?: AbortSignal
) {
  const { data, error, response } = await apiClient.GET("/api/permissions", {
    params: { query: auditQuery(filter, profile) },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new DashboardApiError(
      defaultApiErrorMessage(
        m.dashboard_failed_to_fetch_activity({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.dashboard_failed_to_fetch_activity({}, { locale: getLocale() })
  ).entries;
}
