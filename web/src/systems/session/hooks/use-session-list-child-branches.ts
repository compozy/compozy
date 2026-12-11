import { createContext, useState } from "react";

import { isActiveChildSession } from "../lib/session-hierarchy";
import { visibleThreadChildren, type SessionThreadModel } from "../lib/session-list-threads";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionThreadFoldSet } from "../lib/session-sidebar-scope";
import type { SessionPayload } from "../types";

export const CHILD_BRANCH_LIMIT = 6;
type Disclosure = "all" | ReadonlySet<string>;

interface ChildBranch {
  shown: SessionPayload[];
  foldable: boolean;
  disclosure?: Disclosure;
}

export const ChildBranchesContext = createContext<{
  projections: ReadonlyMap<string, ChildBranch>;
  setExpanded: (key: string, expanded: boolean) => void;
} | null>(null);

/**
 * Keep active, current and selected children past the cap. Remember each reveal
 * until "Show less" so leaving a row or deselecting it never takes it out of focus.
 */
function projectChildBranch(
  children: SessionPayload[],
  disclosure: Disclosure | undefined,
  currentSessionId?: string,
  selectedIds?: ReadonlySet<string>
): ChildBranch {
  const shown = children.slice(0, CHILD_BRANCH_LIMIT);
  let revealed: Set<string> | undefined;
  let foldable = false;
  for (let i = CHILD_BRANCH_LIMIT; i < children.length; i++) {
    const child = children[i]!;
    const key = sessionRowKeyFor(child);
    if (key === currentSessionId || selectedIds?.has(key) || isActiveChildSession(child)) {
      shown.push(child);
      if (disclosure !== "all" && !disclosure?.has(key)) {
        revealed ??= new Set(disclosure);
        revealed.add(key);
      }
    } else if (disclosure === "all" || disclosure?.has(key)) {
      shown.push(child);
      foldable = true;
    }
  }
  return { shown, foldable, disclosure: revealed ?? disclosure };
}

export interface ThreadCatalogInput {
  threads: readonly SessionThreadModel[];
  collapsedThreads: SessionThreadFoldSet;
  currentSessionId?: string;
  selectedIds?: ReadonlySet<string>;
}

function projectThreads(
  { threads, collapsedThreads, currentSessionId, selectedIds }: ThreadCatalogInput,
  disclosures: ReadonlyMap<string, Disclosure>
) {
  const projections = new Map<string, ChildBranch>();
  const retained = new Map<string, Disclosure>();
  let changed = false;
  const shown = (key: string, rows: SessionPayload[]) => {
    const previous = disclosures.get(key);
    if (rows.length <= CHILD_BRANCH_LIMIT && !previous) return rows;
    const branch = projectChildBranch(rows, previous, currentSessionId, selectedIds);
    projections.set(key, branch);
    if (branch.disclosure) retained.set(key, branch.disclosure);
    if (branch.disclosure !== previous) changed = true;
    return branch.shown;
  };
  const sessions: SessionPayload[] = [];
  for (const thread of threads) {
    sessions.push(thread.session);
    if (thread.childSessions.length === 0) continue;
    for (const child of visibleThreadChildren(thread, collapsedThreads, shown))
      sessions.push(child);
  }
  // A removed or folded branch loses its disclosure just as it did on unmount.
  const next = changed || retained.size !== disclosures.size ? retained : disclosures;
  return { sessions, projections, next };
}

/** The catalog and rows consume one projection. Keyboard navigation still sees every child. */
export function useSessionListChildBranches(input: ThreadCatalogInput) {
  const [disclosures, setDisclosures] = useState<ReadonlyMap<string, Disclosure>>(() => new Map());
  const { sessions, projections, next } = projectThreads(input, disclosures);
  if (next !== disclosures) setDisclosures(next);
  const setExpanded = (key: string, expanded: boolean) => {
    setDisclosures(previous => {
      const updated = new Map(previous);
      if (expanded) updated.set(key, "all");
      else updated.delete(key);
      return updated;
    });
  };
  return { sessions, branches: { projections, setExpanded } };
}
