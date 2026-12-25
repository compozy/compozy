import type { SessionDescendantsEscalation, SessionRuntimeLabel } from "../types";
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

/** The group summary occupies the location line. Its attention still reaches the status mark. */
export function resolveSessionRowModelView(
  runtime: SessionRuntimeLabel,
  descendantsEscalation: SessionDescendantsEscalation | null | undefined,
  group: AnnotatedGroupSummary | null
): SessionRowModelView {
  return {
    model: runtimeModelLabel(runtime),
    nextModel: runtimeNextModelLabel(runtime),
    escalation: group && group.needsYou > 0 ? "attention" : descendantsEscalation,
  };
}
