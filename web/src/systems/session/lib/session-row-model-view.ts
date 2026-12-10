import type { SessionDescendantsEscalation } from "../components/session-badge-mark";
import type { SessionRuntimeLabel } from "../hooks/use-session-runtime-label";
import type { AnnotatedGroupSummary } from "./session-annotated-fold";

export interface SessionRowModelView {
  model: string;
  nextModel: string;
  escalation: SessionDescendantsEscalation | null | undefined;
}

function runtimeModelLabel(runtime: SessionRuntimeLabel): string {
  return runtime.model || (runtime.next ? runtime.label : "");
}

function runtimeNextModelLabel(runtime: SessionRuntimeLabel): string {
  return runtime.next ? runtime.next.model || runtime.next.label : "";
}

/**
 * Pure presentation calculation for a session row's model labels and leading escalation.
 * An annotated group head carries its summary on line 2 instead of the model, and escalates
 * its leading mark when a group session needs you.
 */
export function resolveSessionRowModelView(
  runtime: SessionRuntimeLabel,
  descendantsEscalation: SessionDescendantsEscalation | null | undefined,
  group: AnnotatedGroupSummary | null
): SessionRowModelView {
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
