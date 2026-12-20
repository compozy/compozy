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

import type {
  AutomationJob,
  AutomationJobListFilter,
  AutomationJobsListResponse,
  AutomationRun,
  AutomationRunHistoryFilter,
  AutomationRunListFilter,
  AutomationTrigger,
  AutomationTriggerListFilter,
  AutomationTriggersListResponse,
  CreateAutomationJobRequest,
  CreateAutomationTriggerRequest,
  UpdateAutomationJobRequest,
  UpdateAutomationTriggerRequest,
} from "../types";
import { normalizeOptionalText, normalizeRunFilters } from "./automation-api-filters";
import type { ProfileScopeParams } from "@/systems/profiles";

export class AutomationApiError extends Error {
  constructor(
    message: string,
    public readonly status: number
  ) {
    super(message);
    this.name = "AutomationApiError";
  }
}

function requireProfileName(value: string): string {
  const profile = normalizeOptionalText(value);
  if (!profile) {
    throw new AutomationApiError(
      m.automation_automation_profile_is_required({}, { locale: getLocale() }),
      400
    );
  }
  return profile;
}

export async function listAutomationJobs(
  filters: AutomationJobListFilter = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AutomationJobsListResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET("/api/automation/jobs", {
    params: {
      query: {
        scope: filters.scope,
        workspace_id: normalizeOptionalText(filters.workspace_id),
        all_workspaces: filters.all_workspaces,
        workspace_ids: filters.workspace_ids,
        source: filters.source,
        target: filters.target,
        agent_name: normalizeOptionalText(filters.agent_name),
        enabled: filters.enabled,
        q: normalizeOptionalText(filters.q),
        cursor: normalizeOptionalText(filters.cursor),
        limit: filters.limit,
        loop: normalizeOptionalText(filters.loop),
        profile: normalizeOptionalText(filters.profile),
        all_profiles: filters.all_profiles,
      },
    },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_fetch_automation_jobs({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_fetch_automation_jobs({}, { locale: getLocale() })
  );
}

export async function getAutomationJob(
  id: string,
  scope: ProfileScopeParams,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AutomationJob> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/automation/jobs/{id}",
    {
      params: { path: { id }, query: scope },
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
        m.automation_failed_to_fetch_automation_job_id({ id }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_fetch_automation_job_id({ id }, { locale: getLocale() })
  ).job;
}

export async function createAutomationJob(
  body: CreateAutomationJobRequest,
  /** The profile that will own the job. Omitting it files into `default`. */
  profile?: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AutomationJob> {
  const { data, error, response } = await apiClientFor(computerId).POST("/api/automation/jobs", {
    body,
    params: { query: { profile: normalizeOptionalText(profile) } },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_create_automation_job({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_create_automation_job({}, { locale: getLocale() })
  ).job;
}

export async function updateAutomationJob(
  id: string,
  body: UpdateAutomationJobRequest,
  profile: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AutomationJob> {
  const { data, error, response } = await apiClientFor(computerId).PATCH(
    "/api/automation/jobs/{id}",
    {
      params: { path: { id }, query: { profile: requireProfileName(profile) } },
      body,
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
        m.automation_failed_to_update_automation_job_id({ id }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_update_automation_job_id({ id }, { locale: getLocale() })
  ).job;
}

export async function deleteAutomationJob(
  id: string,
  profile: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<void> {
  const { error, response } = await apiClientFor(computerId).DELETE("/api/automation/jobs/{id}", {
    params: { path: { id }, query: { profile: requireProfileName(profile) } },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new AutomationApiError(
        m.automation_automation_job_not_found_id({ id }, { locale: getLocale() }),
        404
      );
    }

    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_delete_automation_job_id({ id }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
}

export async function triggerAutomationJob(
  id: string,
  profile: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AutomationRun> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/automation/jobs/{id}/trigger",
    {
      params: { path: { id }, query: { profile: requireProfileName(profile) } },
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
        m.automation_failed_to_trigger_automation_job_id({ id }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_trigger_automation_job_id({ id }, { locale: getLocale() })
  ).run;
}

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

export async function listAutomationTriggers(
  filters: AutomationTriggerListFilter = {},
  signal?: AbortSignal
): Promise<AutomationTriggersListResponse> {
  const { data, error, response } = await apiClient.GET("/api/automation/triggers", {
    params: {
      query: {
        scope: filters.scope,
        workspace_id: normalizeOptionalText(filters.workspace_id),
        all_workspaces: filters.all_workspaces,
        workspace_ids: filters.workspace_ids,
        source: filters.source,
        target: filters.target,
        enabled: filters.enabled,
        event: normalizeOptionalText(filters.event),
        q: normalizeOptionalText(filters.q),
        cursor: normalizeOptionalText(filters.cursor),
        limit: filters.limit,
        loop: normalizeOptionalText(filters.loop),
        profile: normalizeOptionalText(filters.profile),
        all_profiles: filters.all_profiles,
      },
    },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_fetch_automation_triggers({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_fetch_automation_triggers({}, { locale: getLocale() })
  );
}

export async function getAutomationTrigger(
  id: string,
  scope: ProfileScopeParams,
  signal?: AbortSignal
): Promise<AutomationTrigger> {
  const { data, error, response } = await apiClient.GET("/api/automation/triggers/{id}", {
    params: { path: { id }, query: scope },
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
        m.automation_failed_to_fetch_automation_trigger_id({ id }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_fetch_automation_trigger_id({ id }, { locale: getLocale() })
  ).trigger;
}

export async function createAutomationTrigger(
  body: CreateAutomationTriggerRequest,
  /** The profile that will own the trigger. Omitting it files into `default`. */
  profile?: string,
  signal?: AbortSignal
): Promise<AutomationTrigger> {
  const { data, error, response } = await apiClient.POST("/api/automation/triggers", {
    body,
    params: { query: { profile: normalizeOptionalText(profile) } },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_create_automation_trigger({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_create_automation_trigger({}, { locale: getLocale() })
  ).trigger;
}

export async function updateAutomationTrigger(
  id: string,
  body: UpdateAutomationTriggerRequest,
  profile: string,
  signal?: AbortSignal
): Promise<AutomationTrigger> {
  const { data, error, response } = await apiClient.PATCH("/api/automation/triggers/{id}", {
    params: { path: { id }, query: { profile: requireProfileName(profile) } },
    body,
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
        m.automation_failed_to_update_automation_trigger_id({ id }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_update_automation_trigger_id({ id }, { locale: getLocale() })
  ).trigger;
}

export async function deleteAutomationTrigger(
  id: string,
  profile: string,
  signal?: AbortSignal
): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/automation/triggers/{id}", {
    params: { path: { id }, query: { profile: requireProfileName(profile) } },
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
        m.automation_failed_to_delete_automation_trigger_id({ id }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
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
