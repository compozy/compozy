import type { SessionSection } from "./session-sections";
import {
  activeSignal,
  type ChildSignal,
  type ListedSession,
  type SessionThread,
} from "./session-threads";
import { DEFAULT_VIEW, type FoldDepth } from "./session-view";

/** Children that an open thread shows before "Show more", as on the desktop. */
export const CHILD_LIMIT = 6;

/**
 * What is open. `depth` decides for every group and thread, also for one that loads later. `open`
 * keeps the ones that the user folded or unfolded by hand.
 */
export interface SessionFolds {
  depth: FoldDepth;
  open: ReadonlyMap<string, boolean>;
  /** Threads that show every child. */
  more: ReadonlySet<string>;
}

/** Nothing changed by hand. */
export const foldsAt = (depth: FoldDepth): SessionFolds => ({
  depth,
  open: new Map(),
  more: new Set(),
});

export const DEFAULT_FOLDS = foldsAt(DEFAULT_VIEW.folds);

export interface ChildBranch {
  count: number;
  open: boolean;
  /** The strongest state of the children. A folded thread shows it on its own row. */
  signal: ChildSignal | null;
}

export interface SectionHeaderItem {
  kind: "header";
  key: string;
  section: SessionSection;
  /** Null for a header that does not fold. */
  open: boolean | null;
}

/** The faces of the always-on agents of a section, in one row that scrolls. */
export interface AgentStripItem {
  kind: "agents";
  key: string;
  rows: ListedSession[];
}

export type SessionListItem =
  | SectionHeaderItem
  | AgentStripItem
  | {
      kind: "session";
      key: string;
      row: ListedSession;
      /** Names the thread in its section, for the folds. */
      threadKey: string;
      child: boolean;
      /** Null for a session without children. */
      branch: ChildBranch | null;
    }
  | {
      kind: "more";
      key: string;
      threadKey: string;
      /** Children behind "Show more". 0 shows "Show less". */
      hidden: number;
    };

/**
 * Flattens the sections into the items of one virtualized list. A group does not fold while the user
 * searches, or while a filter reveals a child in it, so a fold never hides a match. The folds of the
 * user stay for later.
 */
export function sessionListItems(
  sections: readonly SessionSection[],
  folds: SessionFolds,
  searching = false
): SessionListItem[] {
  return sections.flatMap(section => {
    const held = searching || section.threads.some(({ revealed }) => revealed);
    const open = held || (folds.open.get(section.key) ?? folds.depth !== "collapsed");
    const content = (): SessionListItem[] =>
      section.sections.length > 0
        ? sessionListItems(section.sections, folds, searching)
        : [
            ...agentItems(section, folds),
            ...section.threads.flatMap(thread => threadItems(thread, section, folds)),
          ];
    if (section.title === null) return content();
    const header: SectionHeaderItem = {
      kind: "header",
      key: `header:${section.key}`,
      section,
      open: held ? null : open,
    };
    return open ? [header, ...content()] : [header];
  });
}

/** The always-on agents above the rows of their section: a strip, or a drawer that starts closed. */
function agentItems({ agents }: SessionSection, folds: SessionFolds): SessionListItem[] {
  if (!agents) return [];
  const { placement, section } = agents;
  if (placement === "strip") {
    const rows = section.threads.map(({ root }) => root);
    // A face cannot open the sessions below its agent, so these threads also keep their row.
    const parents = section.threads.filter(({ children }) => children.length > 0);
    return [
      { kind: "agents", key: `strip:${section.key}`, rows },
      ...parents.flatMap(thread => threadItems(thread, section, folds)),
    ];
  }
  const open = folds.open.get(section.key) ?? folds.depth === "expanded";
  const header: SectionHeaderItem = { kind: "header", key: `header:${section.key}`, section, open };
  if (!open) return [header];
  return [header, ...section.threads.flatMap(thread => threadItems(thread, section, folds))];
}

function threadItems(
  { root, children, childSignal, revealed }: SessionThread,
  section: SessionSection,
  folds: SessionFolds
): SessionListItem[] {
  // A row keeps its key when it moves to another section. Only a repeated thread needs two keys.
  const itemKey = (row: ListedSession) => (section.repeats ? `${section.key}/${row.key}` : row.key);
  const threadKey = itemKey(root);
  const open = revealed || (folds.open.get(threadKey) ?? folds.depth === "expanded");
  const branch = children.length > 0 ? { count: children.length, open, signal: childSignal } : null;
  const rootItem: SessionListItem = {
    kind: "session",
    key: threadKey,
    row: root,
    threadKey,
    child: false,
    branch,
  };
  if (!branch || !open) return [rootItem];

  const all = revealed || folds.more.has(threadKey);
  // Each child keeps its place in the order. "Show more" never hides one that is active.
  const shown = all
    ? children
    : children.filter((row, index) => index < CHILD_LIMIT || activeSignal(row) !== null);
  const items: SessionListItem[] = [
    rootItem,
    ...shown.map(row => ({
      kind: "session" as const,
      key: itemKey(row),
      row,
      threadKey,
      child: true,
      branch: null,
    })),
  ];
  const hidden = children.length - shown.length;
  if (hidden > 0 || (folds.more.has(threadKey) && children.length > CHILD_LIMIT && !revealed)) {
    items.push({ kind: "more", key: `more:${threadKey}`, threadKey, hidden });
  }
  return items;
}

/** Folds an open group or thread, or opens a folded one. */
export const toggleFold = (folds: SessionFolds, key: string, open: boolean): SessionFolds => ({
  ...folds,
  open: new Map(folds.open).set(key, !open),
});

export function toggleMore(folds: SessionFolds, key: string): SessionFolds {
  const more = new Set(folds.more);
  if (!more.delete(key)) more.add(key);
  return { ...folds, more };
}
