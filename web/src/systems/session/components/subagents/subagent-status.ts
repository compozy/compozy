import type { StatusDotTone } from "@compozy/ui";
import type { SubagentStatus, SubagentView } from "./types";
/** Avatar dot per state. Queued draws a hollow indicator ring (`ring` = null tone). */
export interface SubagentDotSignal {
  tone: StatusDotTone | null;
  pulse: boolean;
}

export function subagentDot(status: SubagentStatus): SubagentDotSignal {
  switch (status) {
    case "queued":
      return { tone: null, pulse: false };
    case "running":
      return { tone: "success", pulse: true };
    case "waiting":
      return { tone: "attn", pulse: false };
    case "completed":
      return { tone: "success", pulse: false };
    case "failed":
      return { tone: "destructive", pulse: false };
    case "canceled":
    case "interrupted":
      return { tone: "faint", pulse: false };
  }
}

const LIVE_STATUSES: ReadonlySet<SubagentStatus> = new Set(["queued", "running", "waiting"]);

/** A waiting subagent counts as live: it has not settled. */
export function isSubagentLive(status: SubagentStatus): boolean {
  return LIVE_STATUSES.has(status);
}

/** A requested stop that the other computer did not confirm offers no second stop. */
export function isSubagentStoppable(subagent: SubagentView): boolean {
  return (
    subagent.origin === "delegated" &&
    isSubagentLive(subagent.status) &&
    !subagent.computer?.stop_requested
  );
}

/** The child has work that did not settle, here or after a later message. */
export function isSubagentInFlight(subagent: SubagentView): boolean {
  return isSubagentLive(subagent.status) || subagent.child_activity === "working";
}

/** The work did not settle, and its computer does not answer. */
export function isSubagentOffline(subagent: SubagentView): boolean {
  return subagent.computer?.connection === "offline" && isSubagentInFlight(subagent);
}

/** Its computer confirmed a session, so a row can open it. A local row opens before its child exists. */
export function isSubagentOpenable({ computer }: SubagentView): boolean {
  return !computer || computer.session_id !== null;
}

/** The child waits until a provider account has quota. A question for the operator outranks it. */
export function subagentWaitsForQuota(subagent: SubagentView): boolean {
  return (
    subagent.waiting_for_quota === true &&
    subagent.status !== "waiting" &&
    !subagent.attention_acknowledged
  );
}
