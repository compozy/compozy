import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import {
  apiClientFor,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  type ComputerId,
} from "@/lib/api-client";
import { AgentInstanceApiError } from "@/systems/agent";
import type { FollowUpAction } from "../lib/companion-follow-ups";

export interface FollowUpTarget {
  computerId: ComputerId;
  id: string;
  profile: string;
}

export async function fetchCompanionFollowUps(
  { computerId, id, profile }: FollowUpTarget,
  signal: AbortSignal
) {
  const { data, response, error } = await apiClientFor(computerId).GET(
    "/api/agent-instances/{id}/follow-ups",
    { params: { path: { id }, query: { profile } }, signal }
  );
  if (apiRequestFailed(response, error) || !data) {
    const fallback = m.session_background_follow_load_error({}, { locale: getLocale() });
    throw new AgentInstanceApiError(
      defaultApiErrorMessage(fallback, response, error),
      response.status,
      apiErrorCode(error)
    );
  }
  return data.follow_ups;
}

export async function changeCompanionFollowUp(
  { computerId, id, profile }: FollowUpTarget,
  action: FollowUpAction
) {
  const client = apiClientFor(computerId);
  const params = { path: { id }, query: { profile } };
  const { response, error } = await change();
  if (apiRequestFailed(response, error)) {
    const fallback = m.session_background_follow_save_error({}, { locale: getLocale() });
    throw new AgentInstanceApiError(
      defaultApiErrorMessage(fallback, response, error),
      response.status,
      apiErrorCode(error)
    );
  }

  function change() {
    switch (action.type) {
      case "toggle":
        return client.PATCH("/api/agent-instances/{id}", {
          params,
          body: { follow_ups_enabled: action.enabled },
        });
      case "add":
        return client.POST("/api/agent-instances/{id}/follow-ups", { params, body: action.body });
      case "update":
        return client.PATCH("/api/agent-instances/{id}/follow-ups/{follow_up_id}", {
          params: { ...params, path: { id, follow_up_id: action.id } },
          body: action.body,
        });
    }
  }
}
