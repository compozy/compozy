import { createStoreLogic } from "@xstate/store";
import { persist, rehydrateStore } from "@xstate/store/persist";
import { useSelector } from "@xstate/store-react";

import { isRemoteComputerId } from "@/lib/computer-scope";

import type { FilesRootRef } from "../adapters/files-api";
import { filesRootKey } from "./use-files-search-prefs";

/** How one root's tree was left. */
export interface FilesTreePrefs {
  /** Expanded folders as tree paths (`dir/`), shallowest first. */
  expanded: string[];
  showIgnored: boolean;
}

/** Each restored folder is one listing request, so a reopened tree stays cheap. */
export const FILES_TREE_EXPANDED_LIMIT = 50;
export const FILES_TREE_ROOT_LIMIT = 20;
export const FILES_TREE_PREFS_STORAGE_KEY = "compozy:files:tree:v1";

const DEFAULT_PREFS: FilesTreePrefs = { expanded: [], showIgnored: true };

interface FilesTreePrefsContext {
  /** Least recently changed root first. */
  byRoot: Record<string, FilesTreePrefs>;
}

function depth(path: string): number {
  return path.split("/").length;
}

/** Keeps the shallowest folders, so a kept folder never loses the one above it. */
function boundedExpansion(expanded: readonly string[]): string[] {
  return [...expanded]
    .sort((left, right) => depth(left) - depth(right) || left.localeCompare(right))
    .slice(0, FILES_TREE_EXPANDED_LIMIT);
}

function boundedRoots(byRoot: Record<string, FilesTreePrefs>): Record<string, FilesTreePrefs> {
  return Object.fromEntries(Object.entries(byRoot).slice(-FILES_TREE_ROOT_LIMIT));
}

function normalizedPrefs(value: unknown): FilesTreePrefs | null {
  if (typeof value !== "object" || value === null) return null;
  const record = value as Record<string, unknown>;
  const expanded = Array.isArray(record.expanded)
    ? record.expanded.filter(
        (item): item is string => typeof item === "string" && item.length > 1 && item.endsWith("/")
      )
    : [];
  return {
    expanded: boundedExpansion(expanded),
    showIgnored:
      typeof record.showIgnored === "boolean" ? record.showIgnored : DEFAULT_PREFS.showIgnored,
  };
}

function mergePrefs(
  persisted: Partial<FilesTreePrefsContext>,
  current: FilesTreePrefsContext
): FilesTreePrefsContext {
  const byRoot = { ...current.byRoot };
  const stored = persisted.byRoot;
  if (typeof stored === "object" && stored !== null && !Array.isArray(stored)) {
    for (const [key, value] of Object.entries(stored)) {
      const prefs = normalizedPrefs(value);
      if (prefs) byRoot[key] = prefs;
    }
  }
  return { byRoot: boundedRoots(byRoot) };
}

export const filesTreePrefsLogic = createStoreLogic({
  context: (): FilesTreePrefsContext => ({ byRoot: {} }),
  on: {
    changed: (context, event: { key: string; patch: Partial<FilesTreePrefs> }) => {
      const { [event.key]: previous = DEFAULT_PREFS, ...others } = context.byRoot;
      const next = { ...previous, ...event.patch };
      return {
        byRoot: boundedRoots({
          ...others,
          [event.key]: { ...next, expanded: boundedExpansion(next.expanded) },
        }),
      };
    },
  },
});

export const filesTreePrefsStore = filesTreePrefsLogic
  .createStore()
  .with(persist({ name: FILES_TREE_PREFS_STORAGE_KEY, merge: mergePrefs }));

if (typeof window !== "undefined") {
  window.addEventListener("storage", event => {
    if (event.key === FILES_TREE_PREFS_STORAGE_KEY) void rehydrateStore(filesTreePrefsStore);
  });
}

/** One root's key. Two computers can hold the same workspace id, so a remote root names its own. */
export function filesTreeRootKey(root: FilesRootRef): string {
  const key = filesRootKey(root);
  return isRemoteComputerId(root.computerId) ? `${root.computerId}:${key}` : key;
}

export interface UseFilesTreePrefsResult extends FilesTreePrefs {
  setExpanded: (expanded: readonly string[]) => void;
  setShowIgnored: (showIgnored: boolean) => void;
}

/** The saved tree state of one root: expanded folders and Show ignored. */
export function useFilesTreePrefs(root: FilesRootRef): UseFilesTreePrefsResult {
  const key = filesTreeRootKey(root);
  const prefs = useSelector(
    filesTreePrefsStore,
    snapshot => snapshot.context.byRoot[key] ?? DEFAULT_PREFS
  );
  return {
    ...prefs,
    setExpanded: expanded => {
      const next = boundedExpansion(expanded);
      const saved = filesTreePrefsStore.getSnapshot().context.byRoot[key]?.expanded ?? [];
      if (next.join("\n") === saved.join("\n")) return;
      filesTreePrefsStore.trigger.changed({ key, patch: { expanded: next } });
    },
    setShowIgnored: showIgnored =>
      filesTreePrefsStore.trigger.changed({ key, patch: { showIgnored } }),
  };
}
