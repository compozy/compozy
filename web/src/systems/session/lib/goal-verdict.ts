import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_inspector";

const VERDICTS: ReadonlyMap<string, typeof m.session_inspector_failed> = new Map([
  ["approved", m.session_inspector_verdict_approved],
  ["rejected", m.session_inspector_verdict_rejected],
  ["awaiting_approval", m.session_inspector_verdict_awaiting_approval],
  ["blocked", m.session_inspector_blocked],
  ["error", m.session_inspector_verdict_error],
  ["timeout", m.session_inspector_verdict_timeout],
  ["invalid_output", m.session_inspector_verdict_invalid_output],
]);

/** The words of a verdict. An outcome from a newer daemon keeps its own name. */
export function goalVerdictLabel(outcome: string, locale: Locale): string {
  return VERDICTS.get(outcome)?.({}, { locale }) ?? outcome;
}
