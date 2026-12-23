/** The results of a case. The server decides their strength and which one leads. */
import type { Case, CaseOutcome, Step } from "../types";

export const outcomesIn = (data: Pick<Case, "outcome" | "other_outcomes">): CaseOutcome[] => [
  ...(data.outcome ? [data.outcome] : []),
  ...(data.other_outcomes ?? []),
];

/** The result that one result step shows. The strongest result is not always the one of the path. */
export function outcomeOf(data: Case, step: Pick<Step, "kind" | "attempts">): CaseOutcome | null {
  if (step.kind !== "outcome") return null;
  const all = outcomesIn(data);
  const own = all.find(item =>
    step.attempts.some(attempt => item.attempt_id !== undefined && attempt.id === item.attempt_id)
  );
  return own ?? all.find(item => item.stated_by !== "operator") ?? all[0] ?? null;
}
