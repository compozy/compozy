import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
/**
 * Which selected sessions a lifecycle verb applies to. Pure, so the menus that count and hide
 * verbs never reach the batch runner, its query cache reads, or the network.
 */
import type { SessionPayload } from "../types";
import { isSettledSubagentSession, isSubagentSession } from "./session-hierarchy";
import { sessionIsInLater } from "./session-later-state";

export type BatchVerb = "stop" | "archive" | "unarchive" | "later" | "back-from-later";

/** The skip reason of a subagent session that follows its parent; `batchSkipNote` words it. */
export const BATCH_CHILD_SKIP = "child";

/** The skip reason of a selected subagent row a session-only verb leaves out. */
export const BATCH_SUBAGENT_SKIP = "subagent";

/** Why a selected session sits a verb out; `null` when the verb applies to it. */
export function batchSkipReason(
  action: BatchVerb,
  session: SessionPayload,
  locale: Locale = getLocale()
): string | null {
  const archived = session.archived_at !== null;
  if (session.instance_summary) {
    if (action === "later") return m.session_list_always_on_agent({}, { locale });
    if (!archived && (action === "stop" || action === "archive"))
      return m.session_list_always_on_agent({}, { locale });
  }
  if (action === "stop") {
    if (session.state !== "active" && session.state !== "starting")
      return m.session_list_not_running({}, { locale });
    return archived ? m.session_list_archived_2({}, { locale }) : null;
  }
  // A settled subagent session archives and unarchives on its own; a working one, and Later in
  // both directions, follow the parent (ADR-005).
  if (isSubagentSession(session)) {
    if (action === "unarchive")
      return archived ? null : m.session_list_not_archived({}, { locale });
    if (action !== "archive" || !isSettledSubagentSession(session)) return BATCH_CHILD_SKIP;
  }
  if (action === "later") {
    if (archived) return m.session_list_archived_2({}, { locale });
    return sessionIsInLater(session) ? m.session_list_already_in_later({}, { locale }) : null;
  }
  if (action === "back-from-later")
    return sessionIsInLater(session) ? null : m.session_list_not_in_later({}, { locale });
  if (action === "archive")
    return archived ? m.session_list_already_archived({}, { locale }) : null;
  return archived ? null : m.session_list_not_archived({}, { locale });
}

/** The sessions a verb applies to, and the rest counted by skip reason (with `alsoSkipped`). */
export function splitBatchTargets(
  action: BatchVerb,
  sessions: readonly SessionPayload[],
  alsoSkipped?: ReadonlyMap<string, number>,
  locale: Locale = getLocale()
): { eligible: SessionPayload[]; skipped: Map<string, number> } {
  const eligible: SessionPayload[] = [];
  const skipped = new Map(alsoSkipped);
  for (const session of sessions) {
    const reason = batchSkipReason(action, session, locale);
    if (reason === null) eligible.push(session);
    else skipped.set(reason, (skipped.get(reason) ?? 0) + 1);
  }
  return { eligible, skipped };
}
