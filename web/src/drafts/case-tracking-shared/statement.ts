/** The results of a case, and what the operator can state about it. The server decides their strength. */
import type { Case, CaseOutcome, Step } from "./model";

export type StatementKind = "resolved" | "no_action";

export interface Statement {
  kind: StatementKind;
  note?: string;
}

/** The entry of an operator statement. It follows the path and belongs to no agent. */
export const STATEMENT_STEP = "statement";

export const outcomesIn = (data: Case): CaseOutcome[] => [
  ...(data.outcome ? [data.outcome] : []),
  ...(data.other_outcomes ?? []),
];

export const operatorResult = (data: Case): CaseOutcome | null =>
  outcomesIn(data).find(item => item.stated_by === "operator") ?? null;

/** The result that one entry shows. The strongest result is not always the one of the path. */
export function outcomeOf(data: Case, step: Step): CaseOutcome | null {
  if (step.kind !== "outcome") return null;
  if (step.id === STATEMENT_STEP) return operatorResult(data);
  return outcomesIn(data).find(item => item.stated_by !== "operator") ?? null;
}

/** "No action needed" would not change a case that already has a stronger result. */
export const canStateNoAction = (data: Case) => outcomesIn(data).every(item => item.strength < 2);

const liveIn = (step: Step) =>
  (step.status_totals.running ?? 0) +
  (step.status_totals.queued ?? 0) +
  (step.status_totals.waiting ?? 0);

/** Sessions that a statement does not stop. */
export const liveSessions = (data: Case) => data.steps.reduce((sum, step) => sum + liveIn(step), 0);
