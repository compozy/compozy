import type { SessionDescendantsEscalation } from "../components/session-badge-mark";
import type { SessionPayload } from "../types";
import { useAnnotatedGroupSummary } from "./use-annotated-group-summary";
import type { SessionRuntimeLabel } from "./use-session-runtime-label";

function runtimeModelLabel(runtime: SessionRuntimeLabel): string {
  return runtime.model || (runtime.next ? runtime.label : "");
}

function runtimeNextModelLabel(runtime: SessionRuntimeLabel): string {
  return runtime.next ? runtime.next.model || runtime.next.label : "";
}

/**
 * The model labels and escalation of a session row. An annotated group head (US-018) carries
 * its summary on line 2 instead of the model, and its leading mark shows a group session that
 * needs you.
 */
export function useSessionRowModelView(
  session: SessionPayload,
  runtime: SessionRuntimeLabel,
  descendantsEscalation: SessionDescendantsEscalation | null | undefined
) {
  const group = useAnnotatedGroupSummary(session);
  if (!group) {
    return {
      model: runtimeModelLabel(runtime),
      nextModel: runtimeNextModelLabel(runtime),
      escalation: descendantsEscalation,
    };
  }
  return {
    model: "",
    nextModel: "",
    escalation: group.needsYou > 0 ? ("attention" as const) : descendantsEscalation,
  };
}
