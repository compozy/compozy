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
import { FollowUpSaveError } from "../lib/follow-up-save";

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

/** Fails when the computer saved the change without the answer that the request asked for. */
export async function changeCompanionFollowUp(
  { computerId, id, profile }: FollowUpTarget,
  action: FollowUpAction
) {
  const client = apiClientFor(computerId);
  const params = { path: { id }, query: { profile } };
  const { data, response, error } = await change();
  if (apiRequestFailed(response, error)) {
    const fallback = m.session_background_follow_save_error({}, { locale: getLocale() });
    throw new AgentInstanceApiError(
      defaultApiErrorMessage(fallback, response, error),
      response.status,
      apiErrorCode(error)
    );
  }
  // An older computer ignores a field that it does not know and still answers 200.
  const expects = action.type === "toggle" ? undefined : action.body.expects;
  const saved = data && "follow_up" in data ? data.follow_up.expects : undefined;
  if (expects && saved !== expects) throw new FollowUpSaveError("rule_ignored");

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
