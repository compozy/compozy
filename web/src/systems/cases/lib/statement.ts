/** What the screen needs to know to offer, and to take back, a result that the operator states. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";

import type { Case, CaseOutcome, StatementKind } from "../types";
import { outcomesIn } from "./outcomes";

const LIVE = ["queued", "running", "waiting"] as const;

type Message = (inputs: Record<string, never>, options: { locale: Locale }) => string;

/** The name of each result, in the menu and on its confirmation. */
export const STATEMENT_LABEL: Record<StatementKind, Message> = {
  resolved: m.cases_state_resolved,
  no_action: m.cases_state_no_action,
};

export const operatorStatement = (data: Case): CaseOutcome | null =>
  outcomesIn(data).find(outcome => outcome.stated_by === "operator") ?? null;

/** The wire gives a statement no id, so its kind, time and note tell it from a newer one. */
export const sameStatement = (a: CaseOutcome, b: CaseOutcome) =>
  a.stated_by === b.stated_by && a.kind === b.kind && a.at === b.at && a.note === b.note;

/** "No action needed" would not change a case that already has a stronger result. */
export const statementKinds = (data: Case): StatementKind[] =>
  outcomesIn(data).some(outcome => outcome.strength > 1) ? ["resolved"] : ["resolved", "no_action"];

/**
 * Sessions with queued, working or waiting attempts, as the daemon counts them after a write.
 * Attempts that no page loaded yet are known only by the step totals, one session each.
 */
export function workingSessions(data: Case): number {
  const sessions = new Set<string>();
  let unloaded = 0;
  for (const step of data.steps) {
    const loaded = step.attempts.filter(attempt => LIVE.some(status => status === attempt.status));
    for (const attempt of loaded) {
      if (attempt.session?.session_id) sessions.add(attempt.session.session_id);
    }
    const total = LIVE.reduce((sum, status) => sum + (step.status_totals[status] ?? 0), 0);
    unloaded += Math.max(0, total - loaded.length);
  }
  return sessions.size + unloaded;
}
