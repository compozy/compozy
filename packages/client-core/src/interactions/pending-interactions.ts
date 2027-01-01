/**
 * Reads over the sanitized pending-interaction projection the daemon embeds on every session
 * payload and returns from the interaction reads. Permission requests and agent questions share
 * this record; `kind` tells them apart (`permission`, `clarify`).
 */
import type { components } from "@compozy/client";

import type { PermissionRequest } from "../messages/permission-parts";
import { isReachRequest } from "../messages/reach-question";

export type PendingInteraction = components["schemas"]["PendingInteractionPayload"];

/** The interaction kinds the daemon stores. */
export const PERMISSION_INTERACTION_KIND = "permission";
export const QUESTION_INTERACTION_KIND = "clarify";

/** `orphaned` (its turn ended without an answer) still waits on an answer, so it reads as pending. */
export const PENDING_INTERACTION_STATUSES: ReadonlySet<string> = new Set(["pending", "orphaned"]);

export function isPendingInteraction(interaction: Pick<PendingInteraction, "status">): boolean {
  return PENDING_INTERACTION_STATUSES.has(interaction.status);
}

export function pendingInteractions<T extends Pick<PendingInteraction, "status">>(session: {
  readonly pending_interactions?: readonly T[] | null;
}): T[] {
  return (session.pending_interactions ?? []).filter(isPendingInteraction);
}

/** The agent asked this question before a restart. The answer starts the session again. */
export function isEarlierQuestion(
  interaction: Pick<PendingInteraction, "kind" | "status">
): boolean {
  return interaction.kind === QUESTION_INTERACTION_KIND && interaction.status === "orphaned";
}

/** The input of a reach question, from the sanitized place and action of its row. */
function pendingReachInput({
  agent,
  place,
  action,
}: Pick<PendingInteraction, "agent" | "place" | "action">): Record<string, unknown> {
  if (!place?.label) return {};
  return {
    agent,
    place: place.label,
    target_computer_id: place.computer_id,
    target_computer_name: place.computer_name,
    target_profile: place.profile_id,
    target_session_id: place.session_id,
    target_session_title: place.session_title,
    target_workspace_id: place.workspace_id,
    target_workspace_name: place.workspace_name,
    all_profiles: place.all_profiles === "true",
    action,
  };
}

/**
 * A pending permission row as a decision surface's request. Decisions go to the session and
 * request that asked, so any surface that shows another session's ask answers it in place.
 *
 * The row can hide a part of the action. Only a row that the daemon marks as complete can be
 * allowed. A row from an older computer has no mark, so it reads as incomplete.
 */
export function pendingInteractionPermission(
  ask: Pick<
    PendingInteraction,
    | "provider_request_id"
    | "tool_id"
    | "title"
    | "decisions"
    | "turn_id"
    | "agent"
    | "place"
    | "action"
    | "action_complete"
    | "action_hidden_fields"
    | "resource"
  >
): PermissionRequest {
  // The title of a reach question names the place. The tool ID does not.
  const isReach = isReachRequest({ supportedDecisions: ask.decisions });
  const named = isReach ? ask.title || ask.tool_id : ask.tool_id || ask.title;
  const complete = ask.action_complete === true && (!isReach || Boolean(ask.place?.label));
  return {
    requestId: ask.provider_request_id,
    ...(ask.tool_id ? { toolId: ask.tool_id } : {}),
    toolName: named || "unknown",
    toolInput: isReach ? pendingReachInput(ask) : (ask.action ?? {}),
    action: "",
    resource: ask.resource ?? "",
    supportedDecisions: ask.decisions,
    turnId: ask.turn_id,
    ...(complete ? {} : { incomplete: { hiddenFields: ask.action_hidden_fields ?? [] } }),
  };
}

/** The request of one pending row in the transcript of its session. A request ID can come again. */
export function isPermissionOfInteraction(
  request: Pick<PermissionRequest, "requestId" | "turnId">,
  ask: Pick<PendingInteraction, "provider_request_id" | "turn_id">
): boolean {
  return (
    request.requestId === ask.provider_request_id &&
    (!request.turnId || !ask.turn_id || request.turnId === ask.turn_id)
  );
}

/**
 * The ask stops the agent until the operator decides: every permission, and a question unless the
 * agent asked it as `nonblocking` and keeps working meanwhile.
 */
export function interactionBlocksAgent(
  interaction: Pick<PendingInteraction, "kind" | "mode">
): boolean {
  return interaction.kind !== QUESTION_INTERACTION_KIND || interaction.mode !== "nonblocking";
}

/** A blocking question waits: the agent is stopped on it, so nothing reads as working. */
export function blockingQuestionPending(session: {
  readonly pending_interactions?:
    | readonly Pick<PendingInteraction, "status" | "kind" | "mode">[]
    | null;
}): boolean {
  return (session.pending_interactions ?? []).some(
    interaction =>
      isPendingInteraction(interaction) &&
      interaction.kind === QUESTION_INTERACTION_KIND &&
      interactionBlocksAgent(interaction)
  );
}
