import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import { AutomationApiError } from "./automation-api";
import type {
  AutomationSuggestionAcceptanceResponse,
  CreateAutomationJobRequest,
  AutomationSuggestionDismissalResponse,
  AutomationSuggestionsListResponse,
  AutomationSuggestionStatus,
} from "../types";

export async function listAutomationSuggestions(
  workspaceID: string,
  status: AutomationSuggestionStatus,
  signal?: AbortSignal
): Promise<AutomationSuggestionsListResponse> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/automation/suggestions",
    {
      params: {
        path: { workspace_id: workspaceID },
        query: { status },
      },
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_fetch_automation_suggestions({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_fetch_automation_suggestions({}, { locale: getLocale() })
  );
}

/** Every project's suggestions plus User's, narrowed by the Project filter (operator only). */
export async function listAutomationSuggestionsAggregate(
  workspaceIDs: readonly string[] | undefined,
  status: AutomationSuggestionStatus,
  signal?: AbortSignal
): Promise<AutomationSuggestionsListResponse> {
  const { data, error, response } = await apiClient.GET("/api/automation/suggestions", {
    params: {
      query: {
        all_workspaces: true,
        ...(workspaceIDs?.length ? { workspace_ids: [...workspaceIDs] } : {}),
        status,
      },
    },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_fetch_automation_suggestions({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_fetch_automation_suggestions({}, { locale: getLocale() })
  );
}

export async function acceptAutomationSuggestion(
  workspaceID: string,
  suggestionID: string,
  job?: CreateAutomationJobRequest,
  signal?: AbortSignal
): Promise<AutomationSuggestionAcceptanceResponse> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/automation/suggestions/{suggestion_id}/accept",
    {
      params: { path: { workspace_id: workspaceID, suggestion_id: suggestionID } },
      ...(job ? { body: { job } } : {}),
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_create_job_from_automation_suggestion({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_create_job_from_automation_suggestion({}, { locale: getLocale() })
  );
}

export async function dismissAutomationSuggestion(
  workspaceID: string,
  suggestionID: string,
  signal?: AbortSignal
): Promise<AutomationSuggestionDismissalResponse> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/automation/suggestions/{suggestion_id}/dismiss",
    {
      params: { path: { workspace_id: workspaceID, suggestion_id: suggestionID } },
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    throw new AutomationApiError(
      defaultApiErrorMessage(
        m.automation_failed_to_dismiss_automation_suggestion({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.automation_failed_to_dismiss_automation_suggestion({}, { locale: getLocale() })
  );
}
