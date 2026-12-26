/** One request and its reply: who resumed a session, and whether a reply is missing or late. */
import type { Locale } from "@compozy/i18n";

import { attemptStatusOf, type Attempt, type AttemptStatus, type Case } from "../types";
import { agentText } from "./labels";
import { allRows, findRow, isDeniedStep } from "./selectors";

/** `from` is null when the message is recorded and its sender has no name to show. */
export interface ResumeMessage {
  from: string | null;
}

/** The message that resumed a session, or null when no record names one. */
export function resumeMessage(data: Case, attempt: Attempt, locale: Locale): ResumeMessage | null {
  const link = data.links.find(item => item.to === attempt.id && item.kind === "prompted");
  if (!link) return null;
  const { sender } = link;
  if (sender) {
    return { from: sender.session?.title || sender.title || sender.session?.agent_name || null };
  }
  const row = findRow(data, link.from);
  // The page can leave out the row of the sender. The message is still on record.
  if (!row) return { from: null };
  if (row.attempt.session?.session_id === attempt.session?.session_id) return null;
  if (isDeniedStep(row.step)) return { from: null };
  return { from: row.attempt.session?.title || agentText(row.step, locale) };
}

/** The daemon drops the text of a delegation when it is delivered. Its title still says what was asked. */
export function askedOf(data: Case, attempt: Attempt): string | undefined {
  const delegated = data.links.some(link => link.to === attempt.id && link.kind === "delegated");
  return attempt.asked || (delegated ? attempt.title : undefined);
}

const LIVE: readonly AttemptStatus[] = ["queued", "running", "waiting", "stalled"];

/** A reply that can still arrive. */
export const awaitsReply = (attempt: Attempt) =>
  !attempt.returned && !attempt.ended_at && LIVE.includes(attemptStatusOf(attempt.status));

/** When every loaded run of the session that asked was over, as it was at the reply. */
function askerEndedAt(data: Case, attempt: Attempt, repliedAt: number): string | null {
  const link = data.links.find(
    item => item.to === attempt.id && (item.kind === "delegated" || item.kind === "prompted")
  );
  const asker = link ? findRow(data, link.from)?.attempt.session?.session_id : undefined;
  if (!asker || asker === attempt.session?.session_id) return null;
  let last = "";
  for (const { attempt: run } of allRows(data)) {
    if (run.session?.session_id !== asker) continue;
    if (run.started_at && Date.parse(run.started_at) > repliedAt) continue;
    if (!run.ended_at) return null;
    if (run.ended_at > last) last = run.ended_at;
  }
  return last || null;
}

/** When the period of the attempt ended, or a stated or source result closed the case. */
function caseEndedAt(data: Case, attempt: Attempt): string[] {
  // A case with one period does not number its steps.
  const period = findRow(data, attempt.id)?.step.period ?? 1;
  const own = data.periods?.find(item => item.index === period);
  // The next sighting ends a period, and its result can be older. A daemon without that time gives the end.
  const resolved = own?.resolved_attempt_id === attempt.id ? undefined : own?.resolved_at;
  const ended = resolved ?? own?.ended_at;
  const { outcome } = data;
  const closed =
    outcome?.strength === 3 && outcome.attempt_id !== attempt.id ? outcome.at : undefined;
  return [ended, closed].filter((at): at is string => Boolean(at));
}

/** A reply that came after its case or its asker had ended (US-005 EC-3). */
export function isLateReply(data: Case, attempt: Attempt): boolean {
  const replied = attempt.returned ? attempt.ended_at : undefined;
  if (!replied) return false;
  const at = Date.parse(replied);
  return [askerEndedAt(data, attempt, at), ...caseEndedAt(data, attempt)].some(
    end => end !== null && Date.parse(end) < at
  );
}
