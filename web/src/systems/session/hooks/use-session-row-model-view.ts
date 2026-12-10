import {
  resolveSessionRowModelView,
  type SessionRowModelView,
} from "../lib/session-row-model-view";
import type { SessionPayload } from "../types";
import { useAnnotatedGroupSummary } from "./use-annotated-group-summary";
import type { SessionDescendantsEscalation, SessionRuntimeLabel } from "../types";

/**
 * The model labels and escalation of a session row. An annotated group head (US-018) carries
 * its summary on line 2 instead of the model, and its leading mark shows a group session that
 * needs you.
 */
export function useSessionRowModelView(
  session: SessionPayload,
  runtime: SessionRuntimeLabel,
  descendantsEscalation: SessionDescendantsEscalation | null | undefined
): SessionRowModelView {
  const group = useAnnotatedGroupSummary(session);
  return resolveSessionRowModelView(runtime, descendantsEscalation, group);
}
