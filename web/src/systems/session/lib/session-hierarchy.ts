import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import type { StateGlyphState } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";

import { sessionBadgeSignal } from "./session-badge";
import { sessionOriginKind } from "./session-origin";
import { hasActivePrompt } from "./session-running";
import { sessionComputerOf, sessionRowKey, sessionRowKeyFor } from "./session-row-ref";
import type { SessionPayload } from "../types";

export interface SessionListTree {
  /** Sessions rendered as top-level rows: no loaded parent, or part of a parent cycle. */
  roots: SessionPayload[];
  /** Direct children keyed by parent session id, in the incoming list order. */
  childrenByParent: Map<string, SessionPayload[]>;
}

/** A delegated subagent's own session (ADR-005): summarized on its parent, never a list row. */
export function isSubagentSession(session: SessionPayload): boolean {
  return session.lineage?.spawn_role === "subagent";
}

/**
 * A subagent session whose parent was deleted: it names a parent, and the catalog found no title
 * for it. A parent that only sits outside the page still has its title.
 */
export function isOrphanedSubagentSession(session: SessionPayload): boolean {
  return (
    isSubagentSession(session) &&
    (session.lineage?.parent_session_id?.trim() ?? "") !== "" &&
    (session.parent_title ?? "") === ""
  );
}

/**
 * A subagent session archives on its own only once settled: no turn runs in it and it is not
 * still starting. The daemon stops an idle child first, and refuses a working or starting one
 * (`subagent_archive_requires_settled`).
 */
export function isSettledSubagentSession(session: SessionPayload): boolean {
  return isSubagentSession(session) && session.state !== "starting" && !hasActivePrompt(session);
}

/**
 * The parent a session is governed under. Continued and forked sessions are new
 * top-level sessions the operator started; their source is provenance (the
 * origin pill and divider), not hierarchy. Spawned, provenance and recovery
 * children nest.
 */
export function sessionTreeParentId(session: SessionPayload): string {
  if (sessionOriginKind(session) !== null) return "";
  return session.lineage?.parent_session_id ?? "";
}

/** The topmost session a session is governed under; itself when it has no parent. */
export function sessionTreeRootId(session: SessionPayload): string {
  const parentId = sessionTreeParentId(session);
  return parentId ? session.lineage?.root_session_id || parentId : session.id;
}

/**
 * The parent a session's row nests under in the session list. A continuation
 * keeps its predecessor's place: the catalog resolves the parent its continue
 * chain began under (`tree_parent_session_id`), so a child continued after an
 * interruption stays in its orchestrator's thread (#1644). Continuations of
 * top-level sessions and forks stay roots; the source remains the origin pill.
 */
export function sessionListParentId(session: SessionPayload): string {
  const displayParent = session.tree_parent_session_id?.trim();
  if (displayParent || sessionOriginKind(session) === "continue") return displayParent ?? "";
  return sessionTreeParentId(session);
}

/** The parent of a subagent that a session on another computer started. */
export interface RemoteSubagentParent {
  /** The account ID of the parent's computer. */
  computerId: string;
  sessionId: string;
}

/** True for a subagent of a session on another computer. Its own computer has no parent row for it. */
export function isRemoteSubagentSession(session: SessionPayload): boolean {
  if (!isSubagentSession(session) || session.lineage?.parent_session_id?.trim()) return false;
  return session.started_by?.hidden === true || session.started_by?.kind === "computer";
}

/** `null` for every other session, and for a parent that this reader cannot see. */
export function remoteSubagentParent(session: SessionPayload): RemoteSubagentParent | null {
  if (!isRemoteSubagentSession(session)) return null;
  const computerId = session.started_by?.computer_id?.trim() ?? "";
  const sessionId = session.started_by?.session_id?.trim() ?? "";
  return computerId && sessionId ? { computerId, sessionId } : null;
}

/**
 * The row key of a session's list parent, or `""`. A session and its parent share a computer, but a
 * remote subagent names the computer of its parent by account ID. Rows of this computer have no
 * account ID, so the bare session ID finds a parent here.
 */
export function sessionListParentKey(
  session: SessionPayload,
  listed: { has: (rowKey: string) => boolean }
): string {
  const computerId = sessionComputerOf(session);
  const parentId = sessionListParentId(session);
  if (parentId !== "") return sessionRowKey({ computerId, sessionId: parentId });
  const parent = remoteSubagentParent(session);
  if (!parent) return "";
  const remoteKey = sessionRowKey(parent);
  return listed.has(remoteKey) || !isRemoteComputerId(computerId) ? remoteKey : parent.sessionId;
}

/**
 * Nest every session whose list parent is present in the same page under that
 * parent. Missing parents and cycle participants stay roots so nothing
 * silently vanishes behind pagination or malformed lineage.
 */
export function buildSessionTree(sessions: readonly SessionPayload[]): SessionListTree {
  const listed = new Set(sessions.map(session => sessionRowKeyFor(session)));
  const parentById = new Map(
    sessions.map(
      session => [sessionRowKeyFor(session), sessionListParentKey(session, listed)] as const
    )
  );
  const cycleParticipants = findCycleParticipants(parentById);
  const roots: SessionPayload[] = [];
  const childrenByParent = new Map<string, SessionPayload[]>();
  for (const session of sessions) {
    const rowKey = sessionRowKeyFor(session);
    const parentKey = parentById.get(rowKey) ?? "";
    if (parentKey !== "" && parentById.has(parentKey) && !cycleParticipants.has(rowKey)) {
      const siblings = childrenByParent.get(parentKey);
      if (siblings) {
        siblings.push(session);
      } else {
        childrenByParent.set(parentKey, [session]);
      }
      continue;
    }
    roots.push(session);
  }
  return { roots, childrenByParent };
}

function findCycleParticipants(parentById: ReadonlyMap<string, string>): Set<string> {
  const cycleParticipants = new Set<string>();
  const resolved = new Set<string>();

  for (const sessionId of parentById.keys()) {
    if (resolved.has(sessionId)) continue;

    const path: string[] = [];
    const pathIndexes = new Map<string, number>();
    let currentId = sessionId;
    while (parentById.has(currentId) && !resolved.has(currentId)) {
      const cycleStart = pathIndexes.get(currentId);
      if (cycleStart !== undefined) {
        for (const cycleId of path.slice(cycleStart)) cycleParticipants.add(cycleId);
        break;
      }

      pathIndexes.set(currentId, path.length);
      path.push(currentId);
      const parentId = parentById.get(currentId) ?? "";
      if (parentId === "" || !parentById.has(parentId)) break;
      currentId = parentId;
    }
    for (const pathId of path) resolved.add(pathId);
  }

  return cycleParticipants;
}

/**
 * Every descendant of one thread root, flattened in depth-first list order.
 * The sidebar renders one visual nesting level, so deep chains stay inside
 * their root's thread instead of drifting into unreadable indentation.
 */
export function collectThreadSessions(
  rootId: string,
  childrenByParent: SessionListTree["childrenByParent"]
): SessionPayload[] {
  const collected: SessionPayload[] = [];
  const stack = [...(childrenByParent.get(rootId) ?? [])].reverse();
  while (stack.length > 0) {
    const next = stack.pop();
    if (!next) break;
    collected.push(next);
    const grandchildren = childrenByParent.get(sessionRowKeyFor(next));
    if (grandchildren) {
      for (let index = grandchildren.length - 1; index >= 0; index -= 1) {
        stack.push(grandchildren[index]!);
      }
    }
  }
  return collected;
}

/**
 * Keep matching descendants and their ancestor path in one reverse tree pass.
 * A matching root keeps its complete thread, matching the unfiltered catalog.
 */
export function filterThreadSessions(
  root: SessionPayload,
  childrenByParent: SessionListTree["childrenByParent"],
  matches: (session: SessionPayload) => boolean
): SessionPayload[] | null {
  const descendants = collectThreadSessions(sessionRowKeyFor(root), childrenByParent);
  if (matches(root)) return descendants;

  const visibleIds = new Set<string>();
  for (let index = descendants.length - 1; index >= 0; index -= 1) {
    const session = descendants[index]!;
    const rowKey = sessionRowKeyFor(session);
    const hasVisibleChild = (childrenByParent.get(rowKey) ?? []).some(child =>
      visibleIds.has(sessionRowKeyFor(child))
    );
    if (matches(session) || hasVisibleChild) visibleIds.add(rowKey);
  }
  if (visibleIds.size === 0) return null;
  return descendants.filter(session => visibleIds.has(sessionRowKeyFor(session)));
}

export type ChildSessionSignalState = Extract<StateGlyphState, "attention" | "failed" | "running">;

const CHILD_SIGNAL_RANK: Record<ChildSessionSignalState, number> = {
  attention: 3,
  failed: 2,
  running: 1,
};

/**
 * Most urgent child state, so a collapsed thread never hides an escalation.
 * Urgency is read from the one badge dictionary rather than a local badge list:
 * a child waiting on the operator (attention) outranks a failure or a stuck
 * runtime (failed), which outranks work still in flight (running). `done`,
 * `idle`, `stopped` and `unknown` deliberately raise nothing: finished-unseen
 * work is an inbox item, not an escalation.
 */
export function childSessionSignalState(
  children: readonly SessionPayload[],
  locale: Locale = getLocale()
): ChildSessionSignalState | null {
  let signal: ChildSessionSignalState | null = null;
  for (const child of children) {
    const { state } = sessionBadgeSignal(child.badge, undefined, locale);
    if (state !== "attention" && state !== "failed" && state !== "running") continue;
    if (signal === null || CHILD_SIGNAL_RANK[state] > CHILD_SIGNAL_RANK[signal]) signal = state;
  }
  return signal;
}

/** Counts and accessible text for the child branch. */
export interface ChildSessionSummary {
  activity: string;
  idle: number;
  needsYou: number;
  working: number;
  text: string;
}

/** Summarize only reported states. A finished, failed or unknown child is not idle. */
export function childSessionSummary(
  children: readonly SessionPayload[],
  locale: Locale = getLocale()
): ChildSessionSummary | null {
  let needsYou = 0;
  let working = 0;
  let idle = 0;
  for (const child of children) {
    const { state } = sessionBadgeSignal(child.badge, undefined, locale);
    if (state === "attention") needsYou += 1;
    else if (state === "running") working += 1;
    else if (child.badge === "idle") idle += 1;
  }
  if (!needsYou && !working && !idle) return null;
  const activity = [
    needsYou &&
      `${needsYou} ${needsYou === 1 ? m.session_list_needs_you_2({}, { locale }) : m.session_list_need_you({}, { locale })}`,
    working && m.session_list_working_working({ working }, { locale }),
    idle && m.session_list_idle_idle({ idle }, { locale }),
  ]
    .filter(Boolean)
    .join(" · ");
  const text = `${children.length} ${children.length === 1 ? m.session_list_session({}, { locale }) : m.session_list_sessions({}, { locale })} · ${activity}`;
  return { needsYou, working, idle, activity, text };
}

/**
 * Active child work: a child that needs you, failed or stalled, or is in
 * flight — the states a folded branch signals on its toggle.
 */
export function isActiveChildSession(session: SessionPayload, locale: Locale): boolean {
  const { state } = sessionBadgeSignal(session.badge, undefined, locale);
  return state === "attention" || state === "failed" || state === "running";
}

/**
 * A thread's children with active work first (#1732), so an open branch never
 * hides it behind "Show more". Both parts keep their incoming list order, so
 * ties stay stable and a child returns to its place once it settles.
 */
export function activeChildSessionsFirst(
  children: readonly SessionPayload[],
  locale: Locale
): SessionPayload[] {
  const active: SessionPayload[] = [];
  const rest: SessionPayload[] = [];
  for (const child of children) (isActiveChildSession(child, locale) ? active : rest).push(child);
  return [...active, ...rest];
}
