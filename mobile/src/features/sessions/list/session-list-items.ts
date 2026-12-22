import type { ChildSignal, ListedSession, SessionSection, SessionThread } from "./session-threads";

/** Children that an open thread shows before "Show more", as on the desktop. */
export const CHILD_LIMIT = 6;

/** What the user folded and unfolded. A thread starts open with its first children. */
export interface SessionFolds {
  folded: ReadonlySet<string>;
  /** Threads that show every child. */
  expanded: ReadonlySet<string>;
}

export const NO_FOLDS: SessionFolds = { folded: new Set(), expanded: new Set() };

export interface ChildBranch {
  count: number;
  open: boolean;
  /** The strongest state of the children. A folded thread shows it on its own row. */
  signal: ChildSignal | null;
}

export type SessionListItem =
  | { kind: "header"; key: string; title: string; count: number }
  | {
      kind: "session";
      key: string;
      row: ListedSession;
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

/** Flattens the sections into the items of one virtualized list. */
export function sessionListItems(
  sections: readonly SessionSection[],
  folds: SessionFolds
): SessionListItem[] {
  return sections.flatMap(section => [
    {
      kind: "header" as const,
      key: `header:${section.id}`,
      title: section.title,
      count: section.count,
    },
    ...section.threads.flatMap(thread => threadItems(thread, folds)),
  ]);
}

function threadItems(thread: SessionThread, folds: SessionFolds): SessionListItem[] {
  const { root, children, childSignal, revealed } = thread;
  const threadKey = root.key;
  const open = revealed || !folds.folded.has(threadKey);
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

  const all = revealed || folds.expanded.has(threadKey);
  const shown = all ? children : children.slice(0, CHILD_LIMIT);
  const items: SessionListItem[] = [
    rootItem,
    ...shown.map(row => ({
      kind: "session" as const,
      key: row.key,
      row,
      threadKey,
      child: true,
      branch: null,
    })),
  ];
  if (!revealed && children.length > CHILD_LIMIT) {
    const hidden = children.length - shown.length;
    items.push({ kind: "more", key: `more:${threadKey}`, threadKey, hidden });
  }
  return items;
}

const toggled = (keys: ReadonlySet<string>, key: string): ReadonlySet<string> => {
  const next = new Set(keys);
  if (!next.delete(key)) next.add(key);
  return next;
};

export const toggleThread = (folds: SessionFolds, key: string): SessionFolds => ({
  ...folds,
  folded: toggled(folds.folded, key),
});

export const toggleMore = (folds: SessionFolds, key: string): SessionFolds => ({
  ...folds,
  expanded: toggled(folds.expanded, key),
});
