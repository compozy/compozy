/** Where each row of the list lands: the threads, their context roots and orphans. */
import { isSubagentSession } from "@/systems/session/lib/session-hierarchy";
import type { SessionPayload } from "@/systems/session/types";

export interface Thread {
  root: SessionPayload;
  /** The root is shown only to hold rows that belong to the list. */
  context: boolean;
  /** The root's parent was deleted: the row says so. */
  orphaned: boolean;
  children: SessionPayload[];
  subagents: SessionPayload[];
}

function parentOf(session: SessionPayload) {
  return session.lineage?.parent_session_id ?? "";
}

/**
 * Threads for the rows in view. `context` holds parents outside the list (not archived, or not
 * matching) that are read only to nest rows under them.
 */
export function buildThreads(
  rows: readonly SessionPayload[],
  context: readonly SessionPayload[],
  matches: (session: SessionPayload) => boolean
): Thread[] {
  const byId = new Map([...context, ...rows].map(session => [session.id, session]));
  const inList = new Set(rows.map(session => session.id));
  const threads = new Map<string, Thread>();
  const threadFor = (root: SessionPayload) => {
    let thread = threads.get(root.id);
    if (!thread) {
      thread = {
        root,
        context: !inList.has(root.id) || !matches(root),
        orphaned: parentOf(root) !== "" && root.parent_title === "",
        children: [],
        subagents: [],
      };
      threads.set(root.id, thread);
    }
    return thread;
  };
  for (const session of rows) {
    const parent = byId.get(parentOf(session));
    if (!parent) {
      if (matches(session)) threadFor(session);
      continue;
    }
    if (!matches(session)) continue;
    const thread = threadFor(parent);
    (isSubagentSession(session) ? thread.subagents : thread.children).push(session);
  }
  // A context root with nothing under it has no reason to show; threads sort by their latest row.
  const latest = (thread: Thread) =>
    [thread.root, ...thread.children, ...thread.subagents]
      .map(session => session.updated_at)
      .sort()
      .at(-1) ?? "";
  return [...threads.values()]
    .filter(thread => !thread.context || thread.children.length + thread.subagents.length > 0)
    .sort((left, right) => latest(right).localeCompare(latest(left)));
}
