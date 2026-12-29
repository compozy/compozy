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

/**
 * A pending permission row as a decision surface's request. Decisions go to the session and
 * request that asked, so any surface that shows another session's ask answers it in place.
 */
export function pendingInteractionPermission(
  ask: Pick<
    PendingInteraction,
    "provider_request_id" | "tool_id" | "title" | "decisions" | "turn_id"
  >
): PermissionRequest {
  // The title of a reach question names the place. The tool ID does not.
  const named = isReachRequest({ supportedDecisions: ask.decisions })
    ? ask.title || ask.tool_id
    : ask.tool_id || ask.title;
  return {
    requestId: ask.provider_request_id,
    ...(ask.tool_id ? { toolId: ask.tool_id } : {}),
    toolName: named || "unknown",
    toolInput: {},
    action: "",
    resource: "",
    supportedDecisions: ask.decisions,
    turnId: ask.turn_id,
  };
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
