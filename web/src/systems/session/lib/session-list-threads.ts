import type { SessionAgentLabelOf } from "@compozy/client-core";
import { type Locale, getLocale } from "@compozy/i18n";
import { searchTextIncludes } from "@compozy/ui";
import type { SessionPayload } from "../types";
import { getSessionDisplayTitle } from "./session-display-title";
import {
  activeChildSessionsFirst,
  buildSessionTree,
  filterThreadSessions,
  isSubagentSession,
} from "./session-hierarchy";
import { isNeedsYouBadge, sessionBadgeOf } from "./session-badge";
import { isSessionWorkRunning } from "./session-running";
import { sessionRowKeyFor } from "./session-row-ref";
import {
  annotatedThreadBranches,
  foldsByDefault,
  sessionBranchFolded,
} from "./session-annotated-fold";
import type { SessionListShelf } from "./session-list-shelf";
import type { SessionThreadFoldSet } from "./session-sidebar-scope";

export interface SessionThreadModel {
  session: SessionPayload;
  childSessions: SessionPayload[];
  /** A child row carries `annotation.fold`: the branch folds by default (US-018). */
  foldsByDefault?: boolean;
  /**
   * A client-side filter matched a child row: the branch shows it with its parent. `undefined`
   * when no client-side filter ran; a server search then reveals through the fold set.
   */
  revealed?: boolean;
  /**
   * The expanded `Needs you` tab shows one or more child rows of this thread instead of the lower
   * list. The root still renders as a thread.
   */
  childrenInNeedsYou?: boolean;
}

/** A session matches a trimmed and folded filter by its shown title or agent name. */
function sessionMatchesFilter(
  session: SessionPayload,
  normalizedFilter: string,
  agentLabelOf: SessionAgentLabelOf | undefined,
  locale: Locale
): boolean {
  if (normalizedFilter === "") return true;
  return [getSessionDisplayTitle(session, agentLabelOf, locale), session.agent_name].some(text =>
    searchTextIncludes(text, normalizedFilter)
  );
}

// The last threads built per catalog array. Query results keep their identity
// across renders that change nothing (a fold, a hover), so the threads and every
// row's props stay identical and memoized threads skip the render.
const threadCache = new WeakMap<
  readonly SessionPayload[],
  { filter: string; agentLabelOf?: SessionAgentLabelOf; threads: SessionThreadModel[] }
>();

/**
 * Groups the catalog into provenance threads that survive the filter. A
 * matching descendant keeps its root's thread, so it never renders detached;
 * each thread lists its active children first.
 * The same catalog array and filter return the same threads. A filter matches the title the row
 * shows, so `agentLabelOf` names an untitled agent-started session as its row does.
 */
export function buildSessionListThreads(
  sessions: readonly SessionPayload[],
  normalizedFilter: string,
  agentLabelOf?: SessionAgentLabelOf,
  locale: Locale = getLocale()
): SessionThreadModel[] {
  const labels = normalizedFilter === "" ? undefined : agentLabelOf;
  const cached = threadCache.get(sessions);
  if (cached?.filter === normalizedFilter && cached.agentLabelOf === labels) return cached.threads;
  const threads = groupSessionThreads(sessions, normalizedFilter, labels, locale);
  threadCache.set(sessions, { filter: normalizedFilter, agentLabelOf: labels, threads });
  return threads;
}

/**
 * A shelf's threads. BR-10: on the Always-on shelf every agent is its own row, so a main whose
 * parent is another agent's main is not folded under it; every other shelf keeps the hierarchy.
 * The rows keep the order they were served in. Under a label filter the daemon pages by thread
 * (`label_root_id`, which a spawned main shares with its parent), so a nested main keeps its
 * root thread's place there rather than its own sort position; reordering only the loaded rows
 * could not hold across pages.
 */
export function buildSessionListShelfThreads(
  shelf: SessionListShelf,
  sessions: readonly SessionPayload[],
  normalizedFilter: string,
  agentLabelOf?: SessionAgentLabelOf,
  locale: Locale = getLocale()
): SessionThreadModel[] {
  if (shelf !== "always_on") {
    return buildSessionListThreads(sessions, normalizedFilter, agentLabelOf, locale);
  }
  // A label read brings unfiltered ancestors as context; on this shelf each listed agent stands
  // alone, so a context ancestor (an ordinary parent session) is never a row of its own.
  return sessions.flatMap(session =>
    session.listContext
      ? []
      : buildSessionListThreads([session], normalizedFilter, agentLabelOf, locale)
  );
}

// The last thread built per root row. A refresh that leaves a root and its children alone keeps
// their thread, so the memoized row skips the render when another session changes.
const threadByRoot = new WeakMap<SessionPayload, SessionThreadModel>();

function sharedThread(next: SessionThreadModel): SessionThreadModel {
  const previous = threadByRoot.get(next.session);
  if (
    previous !== undefined &&
    previous.foldsByDefault === next.foldsByDefault &&
    previous.revealed === next.revealed &&
    previous.childSessions.length === next.childSessions.length &&
    previous.childSessions.every((child, index) => child === next.childSessions[index])
  ) {
    return previous;
  }
  threadByRoot.set(next.session, next);
  return next;
}

function groupSessionThreads(
  sessions: readonly SessionPayload[],
  normalizedFilter: string,
  agentLabelOf: SessionAgentLabelOf | undefined,
  locale: Locale
): SessionThreadModel[] {
  const tree = buildSessionTree(sessions);
  const threads: SessionThreadModel[] = [];
  for (const root of tree.roots) {
    const childSessions = filterThreadSessions(root, tree.childrenByParent, session =>
      sessionMatchesFilter(session, normalizedFilter, agentLabelOf, locale)
    );
    if (childSessions === null) continue;
    // Rows, keyboard cycles and selection ranges all walk this one order.
    threads.push(
      sharedThread({
        session: root,
        childSessions: activeChildSessionsFirst(childSessions, locale),
        foldsByDefault: foldsByDefault(childSessions),
        ...(normalizedFilter === ""
          ? {}
          : {
              revealed: childSessions.some(child =>
                sessionMatchesFilter(child, normalizedFilter, agentLabelOf, locale)
              ),
            }),
      })
    );
  }
  return threads;
}

/** Counts every row the threads render, roots and children alike. */
export function countThreadSessions(threads: readonly SessionThreadModel[]): number {
  return threads.reduce((count, thread) => count + 1 + thread.childSessions.length, 0);
}

/** Rows whose own work, subagents included, is running: a folder's leading signal (#1926). */
export function countRunningThreadSessions(threads: readonly SessionThreadModel[]): number {
  let running = 0;
  for (const thread of threads) {
    if (isSessionWorkRunning(thread.session)) running += 1;
    for (const child of thread.childSessions) if (isSessionWorkRunning(child)) running += 1;
  }
  return running;
}

/** Rows whose own badge needs you: a collapsed folder's leading signal, outranking running. */
export function countNeedsYouThreadSessions(
  threads: readonly SessionThreadModel[],
  locale: Locale
): number {
  let needsYou = 0;
  for (const thread of threads) {
    if (isNeedsYouBadge(sessionBadgeOf(thread.session), locale)) needsYou += 1;
    for (const child of thread.childSessions)
      if (isNeedsYouBadge(sessionBadgeOf(child), locale)) needsYou += 1;
  }
  return needsYou;
}

/**
 * Whether a search shows a thread's child rows. A client-side filter says which rows matched. A
 * server search (`q`) returns only matches and their ancestors, so any child row it served is one
 * to show. The rendered list and the closed-rail cycle read this same input.
 */
export function threadRevealed(
  thread: SessionThreadModel,
  collapsedThreads: SessionThreadFoldSet
): boolean {
  if (thread.revealed !== undefined) return thread.revealed;
  return collapsedThreads.filtering === true && thread.childSessions.length > 0;
}

/** Whether a thread's child rows are folded away: the one predicate rows and orders share. */
export function threadCollapsed(
  thread: SessionThreadModel,
  collapsedThreads: SessionThreadFoldSet
): boolean {
  return sessionBranchFolded(collapsedThreads, sessionRowKeyFor(thread.session), {
    foldsByDefault: thread.foldsByDefault === true,
    revealed: threadRevealed(thread, collapsedThreads),
    context: thread.session.listContext === true,
  });
}

/**
 * A subagent row that stays out of its thread's fold. A revealed subagent never folds away (nav
 * VC-02). In a filtered list, subagent rows are the list's matches: they fold with the thread, except
 * the one on screen. Rows, visible order and keyboard share this.
 */
export function subagentStaysOpen(
  session: SessionPayload,
  collapsedThreads: SessionThreadFoldSet
): boolean {
  if (!isSubagentSession(session)) return false;
  return (
    collapsedThreads.foldsSubagents !== true ||
    sessionRowKeyFor(session) === collapsedThreads.current
  );
}

/**
 * Keyboard cycles and selection ranges reach past "Show more". Landing on a child reveals it.
 */
export function threadVisibleOrder(
  threads: readonly SessionThreadModel[],
  collapsedThreads: SessionThreadFoldSet
): string[] {
  return threads.flatMap(thread => {
    const rootKey = sessionRowKeyFor(thread.session);
    if (thread.foldsByDefault) {
      return [
        rootKey,
        ...visibleThreadChildren(thread, collapsedThreads).map(row => sessionRowKeyFor(row)),
      ];
    }
    const collapsed = threadCollapsed(thread, collapsedThreads);
    return [
      rootKey,
      ...thread.childSessions.flatMap(session =>
        !collapsed || subagentStaysOpen(session, collapsedThreads)
          ? [sessionRowKeyFor(session)]
          : []
      ),
    ];
  });
}

/** A branch's cap applies before visiting nested rows. Revealed subagents sit outside it. */
export function visibleThreadChildren(
  thread: SessionThreadModel,
  collapsedThreads: SessionThreadFoldSet,
  shown?: (parentKey: string, children: SessionPayload[]) => SessionPayload[]
): SessionPayload[] {
  if (threadCollapsed(thread, collapsedThreads)) {
    return thread.childSessions.filter(child => subagentStaysOpen(child, collapsedThreads));
  }
  // The order SessionListThread renders: the fold's rows, then the subagents outside it.
  const foldable: SessionPayload[] = [];
  const subagents: SessionPayload[] = [];
  for (const child of thread.childSessions) {
    if (subagentStaysOpen(child, collapsedThreads)) subagents.push(child);
    else foldable.push(child);
  }
  const branches = thread.foldsByDefault ? annotatedThreadBranches(foldable) : null;
  const top = branches?.top ?? foldable;
  const visible = shown?.(sessionRowKeyFor(thread.session), top) ?? top;
  if (!branches) return subagents.length ? visible.concat(subagents) : visible;
  const rows = visible.flatMap(child => {
    const childKey = sessionRowKeyFor(child);
    const below = branches.nested.get(childKey);
    if (!below) return [child];
    const folded = sessionBranchFolded(collapsedThreads, childKey, {
      foldsByDefault: foldsByDefault(below),
      revealed: threadRevealed(thread, collapsedThreads),
      context: child.listContext === true,
    });
    return folded ? [child] : [child, ...(shown?.(childKey, below) ?? below)];
  });
  return [...rows, ...subagents];
}

export type SessionListShortcut = "clear" | "select-all" | "delete";

interface ShortcutKey {
  key: string;
  metaKey: boolean;
  ctrlKey: boolean;
}

/**
 * Maps a list keystroke to its selection verb: Escape clears an active
 * selection, ⌘/Ctrl+A selects every visible row, ⌘/Ctrl+Backspace deletes the
 * selection while no lifecycle action is pending.
 */
export function sessionListShortcut(
  event: ShortcutKey,
  selectionMode: boolean,
  actionPending: boolean
): SessionListShortcut | null {
  if (event.key === "Escape") return selectionMode ? "clear" : null;
  if (!event.metaKey && !event.ctrlKey) return null;
  if (event.key.toLowerCase() === "a") return "select-all";
  if (event.key === "Backspace" && selectionMode && !actionPending) return "delete";
  return null;
}
