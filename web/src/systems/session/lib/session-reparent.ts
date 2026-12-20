import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
import type { SessionPayload } from "../types";
import { isSubagentSession } from "./session-hierarchy";
import { sessionOriginKind } from "./session-origin";
import { isUserControllableSession } from "./session-running";

/**
 * Why `source` cannot move under any session, or `null` when a parent may be
 * chosen. Continued and forked sessions keep their source session as their
 * lineage parent (shown as provenance, not nesting), so they stay where they are.
 */
export function sessionMoveUnderRefusal(
  source: SessionPayload,
  locale: Locale = getLocale()
): string | null {
  if (isSubagentSession(source))
    return m.session_management_subagent_sessions_stay_with_their_parent({}, { locale });
  if (!isUserControllableSession(source)) {
    return m.session_management_only_your_own_sessions_can_move_under_another({}, { locale });
  }
  if (source.archived_at !== null)
    return m.session_management_unarchive_this_session_first({}, { locale });
  if (sessionOriginKind(source) !== null) {
    return m.session_management_continued_and_forked_sessions_stay_linked_to_the({}, { locale });
  }
  if ((source.lineage?.parent_session_id ?? "") !== "") {
    return sessionCanMakeTopLevel(source)
      ? m.session_management_make_this_session_top_level_first_then_move({}, { locale })
      : m.session_management_only_a_top_level_session_can_move_under({}, { locale });
  }
  return null;
}

/**
 * Why `source` cannot become `target`'s child, or `null` when the drop may be
 * offered. The daemon owns the decision and re-validates every rule; this only
 * keeps refused drops from looking possible.
 */
export function sessionAdoptRefusal(
  source: SessionPayload,
  target: SessionPayload,
  locale: Locale = getLocale()
): string | null {
  if (source.id === target.id)
    return m.session_management_a_session_cant_be_its_own_child({}, { locale });
  if (!isUserControllableSession(source) || (source.lineage?.parent_session_id ?? "") !== "") {
    return m.session_management_only_a_top_level_session_can_move_under({}, { locale });
  }
  if (isSubagentSession(source) || isSubagentSession(target)) {
    return m.session_management_subagent_sessions_stay_with_their_parent({}, { locale });
  }
  if (!isUserControllableSession(target))
    return m.session_management_only_a_user_session_can_hold_another_session({}, { locale });
  if (source.archived_at !== null || target.archived_at !== null) {
    return m.session_management_unarchive_both_sessions_first({}, { locale });
  }
  if (source.workspace_id !== target.workspace_id || source.profile_id !== target.profile_id) {
    return m.session_management_both_sessions_must_belong_to_one_project_and({}, { locale });
  }
  if (target.lineage?.root_session_id === source.id) {
    return m.session_management_a_session_cant_move_under_one_of_its({}, { locale });
  }
  return null;
}

/**
 * The sessions `source` may move under, in catalog order: eligible user sessions
 * of its project and profile, never itself or one of its own descendants.
 */
export function sessionParentCandidates(
  source: SessionPayload,
  sessions: readonly SessionPayload[],
  locale: Locale = getLocale()
): SessionPayload[] {
  return sessions.filter(target => sessionAdoptRefusal(source, target, locale) === null);
}

/** A child the operator nested (provenance lineage) can be made top-level again. */
export function sessionCanMakeTopLevel(session: SessionPayload): boolean {
  return (
    isUserControllableSession(session) &&
    session.archived_at === null &&
    session.lineage?.kind === "provenance" &&
    (session.lineage.parent_session_id ?? "") !== ""
  );
}

/**
 * A stopped spawned worker the operator can take over as a normal session. The
 * daemon ends its spawn governance (TTL, parent auto-stop, permission narrowing);
 * subagents stay with their parent, and a running worker must stop first.
 */
export function sessionCanTakeOver(session: SessionPayload): boolean {
  return (
    session.type === "spawned" &&
    !isSubagentSession(session) &&
    session.lineage?.kind === "spawn" &&
    session.state === "stopped" &&
    session.archived_at === null
  );
}
