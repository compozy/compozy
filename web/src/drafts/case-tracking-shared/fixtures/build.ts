import type { Attempt, SessionRef, Step } from "../model";

const WORKSPACE = "ws_demo_storefront";

export function session(id: string, title: string, agent_name: string): SessionRef {
  return { session_id: id, workspace_id: WORKSPACE, title, agent_name, accessible: true };
}

/** An agent step whose attempts carry its id; the last attempt is the chosen one by default. */
export function agentStep(
  step: Pick<Step, "id" | "label" | "agent_name" | "on_main_path" | "worst_status"> &
    Partial<Pick<Step, "chosen_attempt_id" | "attached_to">>,
  attempts: Omit<Attempt, "step_id">[]
): Step {
  return {
    kind: "agent",
    chosen_attempt_id: attempts.at(-1)?.id,
    attached_to: null,
    attempts_total: attempts.length,
    ...step,
    attempts: attempts.map(attempt => ({ ...attempt, step_id: step.id })),
  };
}

export function pointStep(
  id: string,
  kind: "origin" | "outcome",
  label: string,
  on_main_path: boolean,
  worst_status: Step["worst_status"] = "completed"
): Step {
  return {
    id,
    kind,
    label,
    on_main_path,
    attached_to: null,
    attempts: [],
    attempts_total: 0,
    worst_status,
  };
}
