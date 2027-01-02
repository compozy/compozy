export const GOAL_RESULT_REASON = "goal_result";

/** How a linked Goal ended, as its one report in the main chat tells it. */
export type GoalEnding = "done" | "failed" | "stopped" | "exhausted" | "unfinished";

export interface GoalReportView {
  ending: GoalEnding;
  objective?: string;
  /** The last verdict of the verification. */
  outcome?: string;
  blockingIssues: readonly string[];
  failure?: string;
  branch?: string;
  /** Absent when the Goal never got its run, so there is no conversation to open. */
  sessionId?: string;
}

function text(value: unknown): string | undefined {
  return typeof value === "string" && value.trim() ? value.trim() : undefined;
}

/** The state comes from the field. The combined `detail` text is for readers without these fields. */
function endingOf(status: string | undefined): GoalEnding {
  switch (status) {
    case "done":
    case "no-op":
      return "done";
    case "failed":
      return "failed";
    case "canceled":
      return "stopped";
    case "exhausted":
      return "exhausted";
    default:
      return "unfinished";
  }
}

function lines(value: unknown): string[] {
  const unique = new Set<string>();
  for (const line of (text(value) ?? "").split("\n")) {
    const issue = line.trim();
    if (issue) unique.add(issue);
  }
  return [...unique];
}

/** Reads the payload defensively: a malformed field reads as absent. */
export function goalReport(payload: unknown): GoalReportView | null {
  if (typeof payload !== "object" || payload === null) return null;
  const raw = payload as Record<string, unknown>;
  if (raw.reason !== GOAL_RESULT_REASON) return null;
  return {
    ending: endingOf(text(raw.status)),
    objective: text(raw.objective),
    outcome: text(raw.outcome),
    blockingIssues: lines(raw.blocking_issues),
    failure: text(raw.failure),
    branch: text(raw.branch),
    sessionId: text(raw.run_id) ? text(raw.goal_session_id) : undefined,
  };
}
