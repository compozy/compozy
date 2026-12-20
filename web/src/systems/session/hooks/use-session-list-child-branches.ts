import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { createAtomConfig, useAtomState } from "@xstate/store-react";
import { createContext, useLayoutEffect } from "react";

import { isActiveChildSession } from "../lib/session-hierarchy";
import { visibleThreadChildren, type SessionThreadModel } from "../lib/session-list-threads";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionThreadFoldSet } from "../lib/session-sidebar-scope";
import type { SessionPayload } from "../types";

export const CHILD_BRANCH_LIMIT = 6;
type Disclosure = "all" | ReadonlySet<string>;
const branchHistory = createAtomConfig((): ReadonlyMap<string, Disclosure> => new Map());

interface ChildBranch {
  shown: SessionPayload[];
  foldable: boolean;
  disclosure?: Disclosure;
}

export const ChildBranchesContext = createContext<{
  projectionFor: (key: string, children: readonly SessionPayload[]) => ChildBranch | undefined;
  setExpanded: (key: string, expanded: boolean) => void;
} | null>(null);

/**
 * Keep active, current and selected children past the cap. Remember each reveal
 * until "Show less" so leaving a row or deselecting it never takes it out of focus.
 */
function projectChildBranch(
  children: readonly SessionPayload[],
  disclosure: Disclosure | undefined,
  currentSessionId?: string,
  selectedIds?: ReadonlySet<string>,
  locale: Locale = getLocale()
): ChildBranch {
  const shown = children.slice(0, CHILD_BRANCH_LIMIT);
  let revealed: Set<string> | undefined;
  let foldable = false;
  for (let i = CHILD_BRANCH_LIMIT; i < children.length; i++) {
    const child = children[i]!;
    const key = sessionRowKeyFor(child);
    if (key === currentSessionId || selectedIds?.has(key) || isActiveChildSession(child, locale)) {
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
  disclosures: ReadonlyMap<string, Disclosure>,
  locale: Locale = getLocale()
) {
  const projections = new Map<string, ChildBranch | null>();
  const retained = new Map<string, Disclosure>();
  let changed = false;
  const shown = (key: string, rows: SessionPayload[]) => {
    // A repeated parent can have different filtered children. Keep reveals from every visit.
    const previous = retained.get(key) ?? disclosures.get(key);
    if (rows.length <= CHILD_BRANCH_LIMIT) {
      if (previous) retained.set(key, previous);
      return rows;
    }
    const branch = projectChildBranch(rows, previous, currentSessionId, selectedIds, locale);
    // Only a unique parent key identifies a specific list of rows.
    projections.set(key, projections.has(key) ? null : branch);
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
  const projectionFor = (key: string, children: readonly SessionPayload[]) => {
    const branch = projections.get(key);
    return branch === null
      ? projectChildBranch(children, next.get(key), currentSessionId, selectedIds, locale)
      : branch;
  };
  return { sessions, projectionFor, next };
}

/** The catalog and rows consume one projection. Keyboard navigation still sees every child. */
export function useSessionListChildBranches(input: ThreadCatalogInput) {
  const locale = useLocale();

  const [disclosures, history] = useAtomState(branchHistory);
  const { sessions, projectionFor, next } = projectThreads(input, disclosures, locale);
  // Only a committed list can remember a reveal or forget a folded branch.
  useLayoutEffect(() => {
    if (next !== disclosures) history.set(next);
  }, [disclosures, history, next]);
  const setExpanded = (key: string, expanded: boolean) => {
    history.set(previous => {
      const updated = new Map(previous);
      if (expanded) updated.set(key, "all");
      else updated.delete(key);
      return updated;
    });
  };
  return { sessions, branches: { projectionFor, setExpanded } };
}
