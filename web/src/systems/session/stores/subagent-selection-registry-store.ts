import { createStoreLogic } from "@xstate/store";

import {
  subagentParentRowKey,
  subagentTarget,
  type SubagentSelectionEntry,
} from "../lib/subagent-selection";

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

function changedEntries(
  context: SubagentSelectionRegistryContext,
  entries: readonly SubagentSelectionEntry[]
): SubagentSelectionEntry[] {
  // Branches map their pages to new views on every render: compare what the rows say.
  return entries.filter(entry => {
    const previous = context.entries[entry.key];
    return !previous || entrySignature(previous) !== entrySignature(entry);
  });
}

/**
 * The rail's loaded subagent rows, for the bulk selection. Branches publish what they show and
 * leave when they fold; entries outlive the branch, so a selected subagent keeps its verbs while
 * its parent folds, its page scrolls away, or the visible rows reorder. Only a complete roster
 * read (or a delete or archive from the rail) removes a row.
 */
export const subagentSelectionRegistryLogic = createStoreLogic({
  context: (): SubagentSelectionRegistryContext => ({ entries: {}, branches: {} }),
  on: {
    published: (
      context,
      { parentKey, entries }: { parentKey: string; entries: readonly SubagentSelectionEntry[] }
    ) => {
      const keys = entries.map(entry => entry.key);
      const changed = changedEntries(context, entries);
      if (changed.length === 0 && sameKeys(context.branches[parentKey], keys)) return context;
      const next = { ...context.entries };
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
     * A complete roster read of one parent. A retained row it no longer names left the roster
     * (deleted or archived elsewhere, maybe while the branch was folded), so it leaves too; a row
     * it still names takes the roster's view, so a folded row's status stays current.
     */
    rosterRead: (
      context,
      { parentKey, entries }: { parentKey: string; entries: readonly SubagentSelectionEntry[] }
    ) => {
      const roster = new Map(entries.map(entry => [entry.key, entry]));
      const held = Object.values(context.entries).filter(
        entry => subagentParentRowKey(entry.scope) === parentKey
      );
      const gone = held.flatMap(entry => (roster.has(entry.key) ? [] : [entry.key]));
      const changed = changedEntries(
        context,
        held.flatMap(entry => roster.get(entry.key) ?? [])
      );
      if (gone.length === 0 && changed.length === 0) return context;
      const next = { ...context.entries };
      for (const key of gone) delete next[key];
      for (const entry of changed) next[entry.key] = entry;
      return { ...context, entries: next };
    },
    /** A successful action removes the child from every section of its parent. */
    removed: (context, { targets }: { targets: readonly SubagentSelectionEntry[] }) => {
      const removed = new Set(targets.map(entry => subagentTarget(entry).key));
      if (removed.size === 0) return context;
      const gone = new Set<string>();
      for (const entry of Object.values(context.entries)) {
        if (removed.has(subagentTarget(entry).key)) gone.add(entry.key);
      }
      if (gone.size === 0) return context;
      const entries = { ...context.entries };
      for (const key of gone) delete entries[key];
      const branches = Object.fromEntries(
        Object.entries(context.branches).map(([parent, keys]) => [
          parent,
          keys.filter(key => !gone.has(key)),
        ])
      );
      return { entries, branches };
    },
  },
});

export type SubagentSelectionRegistryStore = ReturnType<
  typeof subagentSelectionRegistryLogic.createStore
>;
