import { createStoreLogic } from "@xstate/store";

import { subagentParentRowKey, type SubagentSelectionEntry } from "../lib/subagent-selection";

interface SubagentSelectionRegistryContext {
  /** The latest roster view of every selectable row a branch has shown, by selection key. */
  entries: Readonly<Record<string, SubagentSelectionEntry>>;
  /** The selectable keys each open branch shows, in order, by parent row key. */
  branches: Readonly<Record<string, readonly string[]>>;
}

function entrySignature(entry: SubagentSelectionEntry): string {
  return JSON.stringify([entry.subagent, entry.scope]);
}

function sameKeys(left: readonly string[] | undefined, right: readonly string[]): boolean {
  return (
    left !== undefined &&
    left.length === right.length &&
    left.every((key, index) => key === right[index])
  );
}

/**
 * The rail's loaded subagent rows, for the bulk selection. Branches publish what they show and
 * leave when they fold; entries outlive the branch, so a selected subagent keeps its verbs while
 * its parent folds or its page scrolls away. A row an open branch stops showing is dropped.
 */
export const subagentSelectionRegistryLogic = createStoreLogic({
  context: (): SubagentSelectionRegistryContext => ({ entries: {}, branches: {} }),
  on: {
    published: (
      context,
      {
        parentKey,
        entries,
        complete,
      }: {
        parentKey: string;
        entries: readonly SubagentSelectionEntry[];
        /** The branch read its whole roster; partial or failed reads can omit held rows. */
        complete: boolean;
      }
    ) => {
      const keys = entries.map(entry => entry.key);
      // Branches map their pages to new views on every render: compare what the rows say.
      const changed = entries.filter(entry => {
        const previous = context.entries[entry.key];
        return !previous || entrySignature(previous) !== entrySignature(entry);
      });
      // With its whole roster read, a row the open branch showed and no longer shows left that
      // roster (an archive or delete from an agent, the CLI, or another window): its entry leaves
      // the selection with it. Partial or failed reads keep entries for a later complete read.
      const shown = new Set(keys);
      const gone = complete
        ? (context.branches[parentKey] ?? []).filter(key => !shown.has(key))
        : [];
      if (changed.length === 0 && gone.length === 0 && sameKeys(context.branches[parentKey], keys))
        return context;
      const next = { ...context.entries };
      for (const key of gone) delete next[key];
      for (const entry of changed) next[entry.key] = entry;
      return { entries: next, branches: { ...context.branches, [parentKey]: keys } };
    },
    left: (context, { parentKey }: { parentKey: string }) => {
      if (!(parentKey in context.branches)) return context;
      const branches = Object.fromEntries(
        Object.entries(context.branches).filter(([key]) => key !== parentKey)
      );
      return { ...context, branches };
    },
    /**
     * A complete roster read of one parent: a retained row it no longer names left the roster
     * (deleted or archived elsewhere, maybe while the branch was folded), so it leaves too.
     */
    rosterRead: (context, { parentKey, keys }: { parentKey: string; keys: readonly string[] }) => {
      const present = new Set(keys);
      const gone = Object.values(context.entries).flatMap(entry =>
        subagentParentRowKey(entry.scope) === parentKey && !present.has(entry.key)
          ? [entry.key]
          : []
      );
      if (gone.length === 0) return context;
      const entries = { ...context.entries };
      for (const key of gone) delete entries[key];
      return { ...context, entries };
    },
    /** A deleted or archived subagent leaves the rail; its entry goes with it. */
    removed: (context, { keys }: { keys: readonly string[] }) => {
      const gone = keys.filter(key => key in context.entries);
      if (gone.length === 0) return context;
      const entries = { ...context.entries };
      for (const key of gone) delete entries[key];
      return { ...context, entries };
    },
  },
});

export type SubagentSelectionRegistryStore = ReturnType<
  typeof subagentSelectionRegistryLogic.createStore
>;
