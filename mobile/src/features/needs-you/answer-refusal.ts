import { interactionStateForRefusal, type InteractionState } from "@compozy/client-core";

import { toComputerApiError } from "@/data/api-error";

/** Why an answer did not apply. The request still waits and the choices stay available. */
export type AnswerProblem = "queue-full" | "access-unconfirmed" | "unreachable" | "refused";

/** The state that a refusal proves, such as "no longer available". Null for other errors. */
export function refusedState(error: unknown): InteractionState | null {
  const { status, code } = toComputerApiError(error);
  if (status === 404 && (code === "approval_not_found" || code === "operation_not_found"))
    return { kind: "unavailable" };
  return interactionStateForRefusal({ status, code });
}

export function problemOf(error: unknown): AnswerProblem {
  const { status, code } = toComputerApiError(error);
  if (code === "access_unconfirmed") return "access-unconfirmed";
  return status === 0 ? "unreachable" : "refused";
}
