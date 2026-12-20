import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import {
  apiClient,
  apiClientFor,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type { AutomationRun, AutomationRunHistoryFilter, AutomationRunListFilter } from "../types";
import { normalizeOptionalText, normalizeRunFilters } from "./automation-api-filters";
import { AutomationApiError } from "./automation-api-error";

export async function listAutomationJobRuns(
  id: string,
  filters: AutomationRunHistoryFilter = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AutomationRun[]> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/automation/jobs/{id}/runs",
    {
      params: {
        path: { id },
        query: normalizeRunFilters(filters),
      },
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new AutomationApiError(
        m.automation_automation_job_not_found_id({ id }, { locale: getLocale() }),
        404
      );
    }

    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_fetch_runs_for_automation_job_id({ id }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_fetch_runs_for_automation_job_id({ id }, { locale: getLocale() })
  ).runs;
}

export async function listAutomationTriggerRuns(
  id: string,
  filters: AutomationRunHistoryFilter = {},
  signal?: AbortSignal
): Promise<AutomationRun[]> {
  const { data, error, response } = await apiClient.GET("/api/automation/triggers/{id}/runs", {
    params: {
      path: { id },
      query: normalizeRunFilters(filters),
    },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new AutomationApiError(
        m.automation_automation_trigger_not_found_id({ id }, { locale: getLocale() }),
        404
      );
    }

    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_fetch_runs_for_automation_trigger_id(
          { id },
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
    m.automation_failed_to_fetch_runs_for_automation_trigger_id({ id }, { locale: getLocale() })
  ).runs;
}

export async function listAutomationRuns(
  filters: AutomationRunListFilter = {},
  signal?: AbortSignal
): Promise<AutomationRun[]> {
  const { data, error, response } = await apiClient.GET("/api/automation/runs", {
    params: {
      query: {
        job_id: normalizeOptionalText(filters.job_id),
        trigger_id: normalizeOptionalText(filters.trigger_id),
        status: filters.status,
        since: normalizeOptionalText(filters.since),
        until: normalizeOptionalText(filters.until),
        limit: filters.limit,
        profile: normalizeOptionalText(filters.profile),
        all_profiles: filters.all_profiles,
      },
    },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_fetch_automation_runs({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_fetch_automation_runs({}, { locale: getLocale() })
  ).runs;
}
