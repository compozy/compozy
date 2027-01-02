/**
 * The restart drafts' data, shaped like the contract in `_dx.md`: an impact item has one effect,
 * a schedule waits for reasons, and a report item has one outcome.
 */

export type RestartEffect = "ends" | "continues" | "comes_back" | "reopens";

export type RestartItemKind = "turn" | "terminal" | "question" | "monitor";

export interface RestartImpactItem {
  id: string;
  kind: RestartItemKind;
  effect: RestartEffect;
  /** The session title, the command, the question or what a monitor watches. */
  label: string;
  /** The session that owns a terminal, a question or a monitor. */
  session?: string;
  project: string;
  /** One fact on the right: a port, or how long the command runs. */
  fact?: string;
  /** Arrived while the dialog was open. */
  added?: boolean;
}

/** Why **When idle** still waits. */
export interface RestartWaitReason {
  id: string;
  kind: "turn" | "subagent" | "automation" | "typing";
  label: string;
  project: string;
  /** What runs, in a few words. */
  detail: string;
}

export type RestartOutcome = "needs_you" | "continued" | "relaunched" | "reopened" | "ended";

export interface RestartReportItem {
  id: string;
  kind: RestartItemKind;
  outcome: RestartOutcome;
  label: string;
  session?: string;
  project: string;
  /** Why the item needs a person, or what the restart did with it. */
  reason?: string;
  /** The one action that can settle the item. Absent when none can. */
  action?: "continue" | "run_again" | "open";
}

export interface RestartRecord {
  id: string;
  when: string;
  title: string;
  /** How it started, in the operator's words. */
  cause: string;
  counts: Partial<Record<RestartOutcome, number>>;
  items: readonly RestartReportItem[];
}
